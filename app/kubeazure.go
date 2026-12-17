package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"shellkeep/internal/azcli"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/client-go/tools/remotecommand"
)

// Tier 2: when the remote host has no kubectl, drive the LOCAL `az` CLI (and, for
// Entra-integrated clusters, the local `kubelogin` plugin) to get cluster credentials,
// then talk to the Kubernetes API directly from this machine — tunnelling through the
// same SSH chain when the cluster's API server isn't reachable directly (private AKS).
// No tokens handled by us: az/kubelogin own auth end to end (ADR-0017).

const azCmdTimeout = 45 * time.Second

type AKSClusterRef struct {
	Name             string `json:"name"`
	ResourceGroup    string `json:"resourceGroup"`
	SubscriptionID   string `json:"subscriptionId"`
	SubscriptionName string `json:"subscriptionName"`
}

// locateKubelogin mirrors azcli.Locate's GUI-PATH workaround for a sibling tool.
func locateKubelogin() (string, error) {
	if p, err := exec.LookPath("kubelogin"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{"/opt/homebrew/bin/kubelogin", "/usr/local/bin/kubelogin"}
	case "windows":
		for _, pf := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
			if pf != "" {
				cands = append(cands, filepath.Join(pf, "kubelogin", "kubelogin.exe"))
			}
		}
	default:
		cands = []string{"/usr/bin/kubelogin", "/usr/local/bin/kubelogin", filepath.Join(home, ".local", "bin", "kubelogin")}
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", errors.New("kubelogin not found")
}

// locateKubectl is the same GUI-PATH workaround for the local `kubectl` binary, needed only
// for the ad-hoc "run a kubectl command" box (tier 2 has no other use for a local kubectl).
func locateKubectl() (string, error) {
	if p, err := exec.LookPath("kubectl"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{"/opt/homebrew/bin/kubectl", "/usr/local/bin/kubectl"}
	case "windows":
		for _, pf := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
			if pf != "" {
				cands = append(cands, filepath.Join(pf, "kubectl", "kubectl.exe"))
			}
		}
	default:
		cands = []string{"/usr/bin/kubectl", "/usr/local/bin/kubectl", filepath.Join(home, ".local", "bin", "kubectl")}
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", errors.New("kubectl not found")
}

// azureListClusters discovers AKS clusters across every subscription the signed-in
// identity can see (bounded concurrency; a subscription that errors is skipped, not fatal).
func azureListClusters(parent context.Context, azPath string) ([]AKSClusterRef, error) {
	ctx, cancel := context.WithTimeout(parent, azCmdTimeout)
	defer cancel()
	r := azcli.ExecRunner{Path: azPath}
	out, se, err := r.Run(ctx, "account", "list", "-o", "json", "--only-show-errors")
	if err != nil {
		return nil, azError(se, err)
	}
	var subs []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if json.Unmarshal(out, &subs) != nil || len(subs) == 0 {
		return nil, errors.New("az account list returned nothing usable (run az login)")
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var out2 []AKSClusterRef
	for _, s := range subs {
		wg.Add(1)
		sem <- struct{}{}
		go func(id, name string) {
			defer wg.Done()
			defer func() { <-sem }()
			o, _, err := r.Run(ctx, "aks", "list", "--subscription", id, "-o", "json", "--only-show-errors")
			if err != nil {
				return
			}
			var cl []struct {
				Name          string `json:"name"`
				ResourceGroup string `json:"resourceGroup"`
			}
			if json.Unmarshal(o, &cl) != nil {
				return
			}
			mu.Lock()
			for _, c := range cl {
				out2 = append(out2, AKSClusterRef{Name: c.Name, ResourceGroup: c.ResourceGroup, SubscriptionID: id, SubscriptionName: name})
			}
			mu.Unlock()
		}(s.ID, s.Name)
	}
	wg.Wait()
	sort.Slice(out2, func(i, j int) bool {
		if out2[i].SubscriptionName != out2[j].SubscriptionName {
			return out2[i].SubscriptionName < out2[j].SubscriptionName
		}
		return out2[i].Name < out2[j].Name
	})
	return out2, nil
}

func azError(stderr []byte, err error) error {
	msg := strings.TrimSpace(string(stderr))
	if msg == "" {
		msg = err.Error()
	}
	if len(msg) > 800 {
		msg = msg[:800] + "…"
	}
	return errors.New(msg)
}

// ---- kubeconfig acquisition ----

func azureGetCredentials(parent context.Context, azPath, rg, cluster, subscription string, kubeconfigPath string) error {
	ctx, cancel := context.WithTimeout(parent, azCmdTimeout)
	defer cancel()
	r := azcli.ExecRunner{Path: azPath}
	_, se, err := r.Run(ctx, "aks", "get-credentials",
		"--resource-group", rg, "--name", cluster, "--subscription", subscription,
		"--file", kubeconfigPath, "--overwrite-existing", "--only-show-errors")
	if err != nil {
		return azError(se, err)
	}
	return nil
}

// kubeconfigNeedsConvert is true whenever this kubeconfig involves kubelogin at all — either
// the legacy (pre-1.24 cluster) "auth-provider" shape client-go can no longer use directly, or
// the modern exec-plugin form `az aks get-credentials` already writes for an Entra ID (AAD)
// cluster. Both need `kubelogin convert-kubeconfig -l azurecli` run on them: for the legacy
// form it's a genuine format migration, but even the modern form needs it too, since az's
// default --login mode (typically devicecode) is interactive and hangs/times out when exec'd
// as a backgrounded subprocess with no terminal attached — `-l azurecli` rewrites it to reuse
// the already-signed-in `az` session instead, non-interactively.
func kubeconfigNeedsConvert(raw []byte) bool {
	return bytes.Contains(raw, []byte("auth-provider")) || bytes.Contains(raw, []byte("kubelogin"))
}

// isBareKubelogin is true for the unqualified command name az/kubelogin write into the
// kubeconfig's exec stanza — resolved to an absolute path by fixupExecProviderPath, since a
// GUI app's minimal PATH (unlike a shell's) usually won't contain it (same gotcha as `az`
// itself — see CLAUDE.md).
func isBareKubelogin(cmd string) bool { return cmd == "kubelogin" || cmd == "kubelogin.exe" }

var errKubeloginMissing = errors.New("this cluster uses Microsoft Entra ID authentication via kubelogin, which isn't installed (or isn't somewhere this app can find it). Install it — e.g. brew install Azure/kubelogin/kubelogin, or see github.com/Azure/kubelogin — and try again.")

// execCredentialDiagnostic re-runs the exec-credential plugin (kubelogin) directly, outside
// client-go, to recover its real stderr. client-go's own wrapping on a failing exec plugin
// ("exec: executable ... failed with exit code N") discards whatever the plugin printed, which
// makes a failure like a stale/wrong `az` login or a cache-format mismatch opaque. Returns ""
// if the plugin now succeeds (a transient failure) or printed nothing useful.
func execCredentialDiagnostic(parent context.Context, cfg *rest.Config) string {
	ep := cfg.ExecProvider
	if ep == nil || ep.Command == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ep.Command, ep.Args...)
	if len(ep.Env) > 0 {
		cmd.Env = os.Environ()
		for _, e := range ep.Env {
			cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
		}
	}
	hideWindow(cmd)
	var out, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &se
	if err := cmd.Run(); err == nil {
		return ""
	}
	msg := strings.TrimSpace(se.String())
	if msg == "" {
		msg = strings.TrimSpace(out.String())
	}
	if msg == "" {
		return ""
	}
	return " — " + msg
}

// fixupExecProviderPath rewrites a bare "kubelogin" exec command to its located absolute
// path. Without this, client-go would try to exec "kubelogin" using this process's own PATH
// at token-refresh time — which fails for a GUI app even when kubelogin is installed.
//
// It also gives the kubelogin subprocess a PATH that actually contains `az`: kubelogin's own
// `-l azurecli` login mode shells out to the `az` binary itself (via the Azure SDK's
// AzureCLICredential), hitting the exact same GUI-minimal-PATH problem one level deeper —
// even though this app already located `az` for its own use (azPath), that doesn't help
// kubelogin's later, separate PATH lookup unless we hand it an environment that contains it.
func fixupExecProviderPath(cfg *rest.Config, azPath string) error {
	if cfg.ExecProvider == nil || !isBareKubelogin(cfg.ExecProvider.Command) {
		return nil
	}
	kl, err := locateKubelogin()
	if err != nil {
		return errKubeloginMissing
	}
	cfg.ExecProvider.Command = kl
	if azPath != "" {
		dir := filepath.Dir(azPath)
		path := dir + string(os.PathListSeparator) + os.Getenv("PATH")
		cfg.ExecProvider.Env = append(cfg.ExecProvider.Env, clientcmdapi.ExecEnvVar{Name: "PATH", Value: path})
	}
	return nil
}

// syncKubeconfigFile rewrites the on-disk kubeconfig to match the in-memory *rest.Config this app
// actually ended up using: the resolved kubelogin path and PATH env from fixupExecProviderPath,
// and — for a tunnelled connection — the local tunnel address and TLS server-name override.
//
// Without this, the on-disk file never reflects either fixup. client-go itself is fine (it only
// ever reads the in-memory *rest.Config), but every place this app shells out to the real local
// kubectl binary (the "run a kubectl command" box, and Describe/Logs' kubectl-preferred path)
// passes `--kubeconfig <this file>`, and that subprocess re-reads the unfixed file straight off
// disk — so it fails to find kubelogin (missing PATH entry) or, over a tunnel, tries to reach the
// cluster's real hostname directly instead of through the local tunnel this app opened.
func syncKubeconfigFile(kcPath string, cfg *rest.Config) error {
	kc, err := clientcmd.LoadFromFile(kcPath)
	if err != nil {
		return err
	}
	kctx, ok := kc.Contexts[kc.CurrentContext]
	if !ok {
		return fmt.Errorf("kubeconfig has no current context %q", kc.CurrentContext)
	}
	if cl, ok := kc.Clusters[kctx.Cluster]; ok {
		cl.Server = cfg.Host
		if cfg.TLSClientConfig.ServerName != "" {
			cl.TLSServerName = cfg.TLSClientConfig.ServerName
		}
	}
	if ai, ok := kc.AuthInfos[kctx.AuthInfo]; ok && cfg.ExecProvider != nil {
		ai.Exec = cfg.ExecProvider
	}
	return clientcmd.WriteToFile(*kc, kcPath)
}

func azureConvertKubeconfig(parent context.Context, kubeloginPath, kubeconfigPath string) error {
	ctx, cancel := context.WithTimeout(parent, azCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, kubeloginPath, "convert-kubeconfig", "-l", "azurecli", "--kubeconfig", kubeconfigPath)
	hideWindow(cmd)
	var se bytes.Buffer
	cmd.Stderr = &se
	if err := cmd.Run(); err != nil {
		return azError(se.Bytes(), err)
	}
	return nil
}

// ---- local<->chain tunnel (same technique as forward.go's "L" rule) ----

type azTunnel struct {
	ln net.Listener
}

func newAzureTunnel(ctx context.Context, chain *Chain, targetHostPort string) (*azTunnel, string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	t := &azTunnel{ln: ln}
	go func() { <-ctx.Done(); ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				up, err := chain.Leaf.Dial("tcp", targetHostPort)
				if err != nil {
					return
				}
				defer up.Close()
				var wg sync.WaitGroup
				wg.Add(2)
				go func() { defer wg.Done(); io.Copy(up, c) }()
				go func() { defer wg.Done(); io.Copy(c, up) }()
				wg.Wait()
			}()
		}
	}()
	return t, ln.Addr().String(), nil
}

func (t *azTunnel) Close() { t.ln.Close() }

// looksUnreachable decides whether a failed API call is worth retrying over a tunnel
// (network-shaped) versus surfacing immediately (credentials rejected outright).
func looksUnreachable(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsUnauthorized(err) || apierrors.IsForbidden(err) {
		return false
	}
	// Interface satisfaction alone is not enough: *url.Error always implements net.Error
	// structurally, regardless of cause, so a non-network failure (e.g. a missing exec
	// credential plugin) would otherwise be misclassified as "worth retrying over a tunnel".
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return true
	}
	m := strings.ToLower(err.Error())
	for _, s := range []string{"timeout", "no such host", "connection refused", "deadline exceeded", "network is unreachable", "no route to host", "i/o timeout"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

// ---- session: one connected AKS cluster, reachable directly or via tunnel ----

type azureSession struct {
	clientset  *kubernetes.Clientset
	restConfig *rest.Config
	tunnel     *azTunnel
	label      string // "<cluster> (Azure CLI)" or "<cluster> (Azure CLI, tunnelled)"
	// kubeconfigDir/kubeconfigPath: kept alive (not deleted right after connecting, unlike the
	// clientset/restConfig which embed everything they need in memory) so ad-hoc `kubectl`
	// commands can reuse the same file; removed in close().
	kubeconfigDir  string
	kubeconfigPath string
}

func (a *azureSession) close() {
	if a.tunnel != nil {
		a.tunnel.Close()
	}
	if a.kubeconfigDir != "" {
		os.RemoveAll(a.kubeconfigDir)
	}
}

func buildClientset(kubeconfigPath, azPath string) (*kubernetes.Clientset, *rest.Config, error) {
	cfg, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath)
	if err != nil {
		return nil, nil, err
	}
	cfg.Timeout = 10 * time.Second
	if err := fixupExecProviderPath(cfg, azPath); err != nil {
		return nil, nil, err
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, nil, err
	}
	return cs, cfg, nil
}

func probeDirect(parent context.Context, cs *kubernetes.Clientset) error {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	_, err := cs.CoreV1().Namespaces().List(ctx, metav1.ListOptions{Limit: 1})
	return err
}

// connectAzureSession runs the full tier-2 handshake: get-credentials, optional kubelogin
// convert, a direct API probe, and — only if that looks like a network problem rather than
// a rejected credential — a tunnel through the already-open chain to the cluster's API server.
func connectAzureSession(ctx context.Context, chain *Chain, tmpBase, azPath, rg, cluster, subscription string) (*azureSession, []string, error) {
	if err := os.MkdirAll(tmpBase, 0o700); err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp(tmpBase, "akscfg-")
	if err != nil {
		return nil, nil, err
	}
	keepDir := false
	defer func() {
		if !keepDir {
			os.RemoveAll(dir)
		}
	}()
	kcPath := filepath.Join(dir, "config")

	if err := azureGetCredentials(ctx, azPath, rg, cluster, subscription, kcPath); err != nil {
		return nil, nil, fmt.Errorf("az aks get-credentials failed: %v", err)
	}
	raw, err := os.ReadFile(kcPath)
	if err != nil {
		return nil, nil, errors.New("az reported success but wrote no kubeconfig")
	}
	if kubeconfigNeedsConvert(raw) {
		kl, kerr := locateKubelogin()
		if kerr != nil {
			return nil, nil, errKubeloginMissing
		}
		if err := azureConvertKubeconfig(ctx, kl, kcPath); err != nil {
			return nil, nil, fmt.Errorf("kubelogin convert-kubeconfig failed: %v", err)
		}
	}

	cs, cfg, err := buildClientset(kcPath, azPath)
	if err != nil {
		if errors.Is(err, errKubeloginMissing) {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("cannot build Kubernetes client from kubeconfig: %v", err)
	}

	if err := probeDirect(ctx, cs); err == nil {
		ns, _ := listNamespaceNames(ctx, cs)
		_ = syncKubeconfigFile(kcPath, cfg) // best-effort: only affects the optional local-kubectl paths
		keepDir = true
		return &azureSession{clientset: cs, restConfig: cfg, label: cluster + " (Azure CLI)", kubeconfigDir: dir, kubeconfigPath: kcPath}, ns, nil
	} else if !looksUnreachable(err) {
		return nil, nil, fmt.Errorf("cluster rejected the Azure CLI credentials: %v%s", err, execCredentialDiagnostic(ctx, cfg))
	}

	host := strings.TrimSpace(cfg.Host)
	u, perr := url.Parse(host)
	if perr != nil || u.Hostname() == "" {
		return nil, nil, fmt.Errorf("cluster is not directly reachable and its API server address (%q) could not be parsed for tunnelling", host)
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	fqdn := u.Hostname()

	tun, localAddr, err := newAzureTunnel(ctx, chain, net.JoinHostPort(fqdn, port))
	if err != nil {
		return nil, nil, fmt.Errorf("could not open a local tunnel: %v", err)
	}
	_, cfgT, err := buildClientset(kcPath, azPath)
	if err != nil {
		tun.Close()
		return nil, nil, err
	}
	cfgT.Host = "https://" + localAddr
	if cfgT.TLSClientConfig.ServerName == "" {
		cfgT.TLSClientConfig.ServerName = fqdn
	}
	csT, err := kubernetes.NewForConfig(cfgT)
	if err != nil {
		tun.Close()
		return nil, nil, err
	}
	if err := probeDirect(ctx, csT); err != nil {
		tun.Close()
		if looksUnreachable(err) {
			return nil, nil, fmt.Errorf("cluster's API server (%s) isn't reachable directly, and tunnelling through this host didn't reach it either: %v", fqdn, err)
		}
		return nil, nil, fmt.Errorf("cluster rejected the Azure CLI credentials over the tunnel: %v%s", err, execCredentialDiagnostic(ctx, cfgT))
	}
	ns, _ := listNamespaceNames(ctx, csT)
	_ = syncKubeconfigFile(kcPath, cfgT) // best-effort: only affects the optional local-kubectl paths
	keepDir = true
	return &azureSession{clientset: csT, restConfig: cfgT, tunnel: tun, label: cluster + " (Azure CLI, tunnelled via this host)", kubeconfigDir: dir, kubeconfigPath: kcPath}, ns, nil
}

func listNamespaceNames(ctx context.Context, cs *kubernetes.Clientset) ([]string, error) {
	nctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	l, err := cs.CoreV1().Namespaces().List(nctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(l.Items))
	for _, n := range l.Items {
		out = append(out, n.Name)
	}
	return out, nil
}

// ---- typed-object -> DTO conversions (same DTOs as the remote/kubectl path, kube.go) ----

func fromCorePod(p corev1.Pod) KubePod {
	ready, max := 0, 0
	for _, cs := range p.Status.ContainerStatuses {
		if cs.Ready {
			ready++
		}
		if int(cs.RestartCount) > max {
			max = int(cs.RestartCount)
		}
	}
	names := make([]string, 0, len(p.Spec.Containers))
	for _, c := range p.Spec.Containers {
		names = append(names, c.Name)
	}
	status := string(p.Status.Phase)
	if p.Status.Reason != "" {
		status = p.Status.Reason
	}
	for _, cs := range p.Status.ContainerStatuses {
		if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
			status = cs.State.Waiting.Reason
		} else if cs.State.Terminated != nil && cs.State.Terminated.Reason != "" {
			status = cs.State.Terminated.Reason
		}
	}
	if p.Status.Phase == corev1.PodSucceeded {
		status = "Completed"
	}
	if p.DeletionTimestamp != nil {
		status = "Terminating"
	}
	return KubePod{
		Name: p.Name, Namespace: p.Namespace, Ready: fmt.Sprintf("%d/%d", ready, len(p.Spec.Containers)), Status: status,
		Restarts: max, Node: p.Spec.NodeName, Containers: names, CreatedAt: p.CreationTimestamp.Unix(),
	}
}

func azureList(ctx context.Context, az *azureSession, resource, namespace string) (any, error) {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cs := az.clientset
	switch resource {
	case "pods":
		l, err := cs.CoreV1().Pods(namespace).List(cctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items := make([]KubePod, 0, len(l.Items))
		for _, p := range l.Items {
			items = append(items, fromCorePod(p))
		}
		return items, nil
	case "deployments":
		l, err := cs.AppsV1().Deployments(namespace).List(cctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items := make([]KubeDeployment, 0, len(l.Items))
		for _, d := range l.Items {
			want := int32(1)
			if d.Spec.Replicas != nil {
				want = *d.Spec.Replicas
			}
			items = append(items, KubeDeployment{
				Name: d.Name, Namespace: d.Namespace, Ready: fmt.Sprintf("%d/%d", d.Status.ReadyReplicas, want),
				UpToDate: int(d.Status.UpdatedReplicas), Available: int(d.Status.AvailableReplicas), CreatedAt: d.CreationTimestamp.Unix(),
			})
		}
		return items, nil
	case "services":
		l, err := cs.CoreV1().Services(namespace).List(cctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items := make([]KubeService, 0, len(l.Items))
		for _, sv := range l.Items {
			ports := make([]string, 0, len(sv.Spec.Ports))
			for _, p := range sv.Spec.Ports {
				if p.NodePort != 0 {
					ports = append(ports, fmt.Sprintf("%d:%d/%s", p.Port, p.NodePort, p.Protocol))
				} else {
					ports = append(ports, fmt.Sprintf("%d/%s", p.Port, p.Protocol))
				}
			}
			ext := strings.Join(sv.Spec.ExternalIPs, ",")
			if ext == "" {
				ips := make([]string, 0, len(sv.Status.LoadBalancer.Ingress))
				for _, i := range sv.Status.LoadBalancer.Ingress {
					if i.IP != "" {
						ips = append(ips, i.IP)
					} else if i.Hostname != "" {
						ips = append(ips, i.Hostname)
					}
				}
				ext = strings.Join(ips, ",")
			}
			items = append(items, KubeService{
				Name: sv.Name, Namespace: sv.Namespace, Type: string(sv.Spec.Type), ClusterIP: sv.Spec.ClusterIP, ExternalIP: ext,
				Ports: strings.Join(ports, ","), CreatedAt: sv.CreationTimestamp.Unix(),
			})
		}
		return items, nil
	case "nodes":
		l, err := cs.CoreV1().Nodes().List(cctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items := make([]KubeNode, 0, len(l.Items))
		for _, n := range l.Items {
			status := "NotReady"
			for _, c := range n.Status.Conditions {
				if c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue {
					status = "Ready"
				}
			}
			roles := make([]string, 0, 2)
			for k := range n.Labels {
				if r, ok := strings.CutPrefix(k, "node-role.kubernetes.io/"); ok && r != "" {
					roles = append(roles, r)
				}
			}
			sort.Strings(roles)
			roleStr := strings.Join(roles, ",")
			if roleStr == "" {
				roleStr = "<none>"
			}
			cpu := n.Status.Capacity[corev1.ResourceCPU]
			mem := n.Status.Capacity[corev1.ResourceMemory]
			items = append(items, KubeNode{
				Name: n.Name, Status: status, Roles: roleStr, Version: n.Status.NodeInfo.KubeletVersion,
				CPU: cpu.String(), Memory: mem.String(), CreatedAt: n.CreationTimestamp.Unix(),
			})
		}
		return items, nil
	case "events":
		l, err := cs.CoreV1().Events(namespace).List(cctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items := make([]KubeEvent, 0, len(l.Items))
		for _, e := range l.Items {
			last := e.LastTimestamp.Time
			if last.IsZero() {
				last = e.FirstTimestamp.Time
			}
			count := e.Count
			if count == 0 {
				count = 1
			}
			items = append(items, KubeEvent{
				Type: e.Type, Reason: e.Reason, Object: e.InvolvedObject.Kind + "/" + e.InvolvedObject.Name,
				Message: e.Message, Count: int(count), LastSeen: last.Unix(),
			})
		}
		sort.Slice(items, func(i, j int) bool { return items[i].LastSeen > items[j].LastSeen })
		return items, nil
	default:
		return nil, fmt.Errorf("unsupported resource %q", resource)
	}
}

// azureDescribe prefers the local kubectl binary, when installed, for output that's byte-identical
// to real `kubectl describe <resource> <name>` (full labels/annotations/env/volumes/resources etc.,
// matching tier 1's remote-kubectl describe). Pods additionally fall back to a smaller, hand-built
// client-go summary when kubectl isn't available; other resource kinds have no such fallback (this
// client-go object doesn't carry everything `describe` normally shows for them), so describing those
// without a local kubectl install returns an error instead of an incomplete summary.
func azureDescribe(ctx context.Context, az *azureSession, resource, namespace, name string) (string, error) {
	if kubectlPath, kerr := locateKubectl(); kerr == nil {
		args := []string{"describe", resource, name}
		if resource != "nodes" {
			args = append(args, "-n", namespace)
		}
		if out, err := runLocalKubectl(ctx, kubectlPath, az.kubeconfigPath, args...); err == nil {
			return out, nil
		}
	}
	if resource != "pods" {
		return "", fmt.Errorf("describing %s needs kubectl installed locally (no built-in fallback for this resource type)", resource)
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	pod, err := az.clientset.CoreV1().Pods(namespace).Get(cctx, name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	events, _ := az.clientset.CoreV1().Events(namespace).List(cctx, metav1.ListOptions{
		FieldSelector: "involvedObject.name=" + name,
	})
	var b strings.Builder
	fmt.Fprintf(&b, "Name:       %s\n", pod.Name)
	fmt.Fprintf(&b, "Namespace:  %s\n", pod.Namespace)
	fmt.Fprintf(&b, "Node:       %s\n", pod.Spec.NodeName)
	fmt.Fprintf(&b, "Status:     %s\n", pod.Status.Phase)
	fmt.Fprintf(&b, "Pod IP:     %s\n", pod.Status.PodIP)
	fmt.Fprintf(&b, "Start Time: %s\n", pod.CreationTimestamp.Time.Format(time.RFC1123))

	b.WriteString("\nContainers:\n")
	statusByName := map[string]corev1.ContainerStatus{}
	for _, cs := range pod.Status.ContainerStatuses {
		statusByName[cs.Name] = cs
	}
	for _, c := range pod.Spec.Containers {
		fmt.Fprintf(&b, "  %s:\n    Image:   %s\n", c.Name, c.Image)
		if cs, ok := statusByName[c.Name]; ok {
			fmt.Fprintf(&b, "    Ready:   %v    Restarts: %d\n", cs.Ready, cs.RestartCount)
			switch {
			case cs.State.Waiting != nil:
				fmt.Fprintf(&b, "    State:   Waiting — %s: %s\n", cs.State.Waiting.Reason, cs.State.Waiting.Message)
			case cs.State.Running != nil:
				fmt.Fprintf(&b, "    State:   Running since %s\n", cs.State.Running.StartedAt.Time.Format(time.RFC1123))
			case cs.State.Terminated != nil:
				fmt.Fprintf(&b, "    State:   Terminated — %s: %s\n", cs.State.Terminated.Reason, cs.State.Terminated.Message)
			}
		}
	}

	b.WriteString("\nConditions:\n")
	for _, c := range pod.Status.Conditions {
		fmt.Fprintf(&b, "  %-18s %s\n", c.Type, c.Status)
	}

	b.WriteString("\nEvents:\n")
	if events != nil && len(events.Items) > 0 {
		sort.Slice(events.Items, func(i, j int) bool {
			return events.Items[i].LastTimestamp.Time.Before(events.Items[j].LastTimestamp.Time)
		})
		for _, e := range events.Items {
			fmt.Fprintf(&b, "  %-8s %-20s %-20s %s\n", e.Type, e.Reason, e.LastTimestamp.Time.Format(time.RFC3339), e.Message)
		}
	} else {
		b.WriteString("  <none>\n")
	}
	return b.String(), nil
}

func azureLogs(ctx context.Context, az *azureSession, namespace, name, container string) (string, error) {
	if kubectlPath, kerr := locateKubectl(); kerr == nil {
		args := []string{"logs", name, "-n", namespace, "--tail=300"}
		if container != "" {
			args = append(args, "-c", container)
		}
		if out, err := runLocalKubectl(ctx, kubectlPath, az.kubeconfigPath, args...); err == nil {
			return out, nil
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tail := int64(300)
	opts := &corev1.PodLogOptions{TailLines: &tail}
	if container != "" {
		opts.Container = container
	}
	raw, err := az.clientset.CoreV1().Pods(namespace).GetLogs(name, opts).DoRaw(cctx)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ---- ad-hoc "run a kubectl command" box (tier 2 only needs a local kubectl for this) ----

// splitKubectlArgs is a minimal shell-word tokenizer (single/double quotes, backslash escapes inside
// double quotes) — enough for the common `kubectl` argument shapes (quoted JSON patches,
// label selectors with spaces) without pulling in a shell to interpret the user's text.
func splitKubectlArgs(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inSingle, inDouble, has := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(c)
			}
		case inDouble:
			if c == '"' {
				inDouble = false
			} else if c == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
				i++
				cur.WriteByte(s[i])
			} else {
				cur.WriteByte(c)
			}
		case c == '\'':
			inSingle, has = true, true
		case c == '"':
			inDouble, has = true, true
		case c == ' ' || c == '\t':
			if has || cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteByte(c)
			has = true
		}
	}
	if inSingle || inDouble {
		return nil, errors.New("unmatched quote in command")
	}
	if has || cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args, nil
}

// azureRunKubectlCmd runs one ad-hoc `kubectl` command against this session's cluster, using
// the LOCAL kubectl binary (the one place tier 2 needs it) and the kubeconfig already built
// for this session — including its tunnel, if one is in use.
// runLocalKubectl runs the local kubectl binary non-interactively (one-shot, no PTY) against
// this session's kubeconfig. Shared by the ad-hoc run box and, where kubectl happens to be
// installed, by Describe/Logs — so their output matches real kubectl byte-for-byte instead of
// this app's own (necessarily incomplete) client-go-based approximation of it.
func runLocalKubectl(parent context.Context, kubectlPath, kubeconfigPath string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, kubectlPath, append([]string{"--kubeconfig", kubeconfigPath}, args...)...)
	hideWindow(cmd)
	var out, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &se
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(se.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return out.String(), nil
}

func azureRunKubectlCmd(parent context.Context, az *azureSession, argsRaw string) (string, error) {
	kubectlPath, err := locateKubectl()
	if err != nil {
		return "", errors.New("kubectl isn't installed on this computer (or isn't somewhere this app can find it). Install it — see kubernetes.io/docs/tasks/tools/install-kubectl — to run ad-hoc commands here.")
	}
	args, err := splitKubectlArgs(argsRaw)
	if err != nil {
		return "", err
	}
	if len(args) == 0 {
		return "", errors.New("empty command")
	}
	return runLocalKubectl(parent, kubectlPath, az.kubeconfigPath, args...)
}

// ---- pod exec (remotecommand over the same, possibly tunnelled, rest.Config) ----

func azureExecPod(ctx context.Context, az *azureSession, namespace, pod, container, shell string, stdin io.Reader, stdout, stderr io.Writer, sizeQ remotecommand.TerminalSizeQueue) error {
	cmd := []string{"sh"}
	if shell == "bash" {
		cmd = []string{"bash"}
	}
	req := az.clientset.CoreV1().RESTClient().Post().Resource("pods").Namespace(namespace).Name(pod).SubResource("exec")
	req.VersionedParams(&corev1.PodExecOptions{
		Container: container,
		Command:   cmd,
		Stdin:     true,
		Stdout:    true,
		Stderr:    true,
		TTY:       true,
	}, scheme.ParameterCodec)
	exec, err := remotecommand.NewSPDYExecutor(az.restConfig, "POST", req.URL())
	if err != nil {
		return err
	}
	return exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin: stdin, Stdout: stdout, Stderr: stderr, Tty: true, TerminalSizeQueue: sizeQ,
	})
}

// ---- dispatch for the main "kube" JSONStream once in tier-2 (azure) mode ----

func handleKubeAzureReq(az *azureSession, respond func(int, any, error), m kubeMsg) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch m.Op {
	case "contexts":
		respond(m.ID, map[string]any{"contexts": []string{az.label}}, nil)
	case "namespaces":
		ns, err := listNamespaceNames(ctx, az.clientset)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		respond(m.ID, map[string]any{"namespaces": ns}, nil)
	case "list":
		if !validResources[m.Resource] {
			respond(m.ID, nil, fmt.Errorf("unsupported resource %q", m.Resource))
			return
		}
		items, err := azureList(ctx, az, m.Resource, m.Namespace)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		respond(m.ID, map[string]any{"items": items}, nil)
	case "describe":
		res := m.Resource
		if res == "" {
			res = "pods"
		}
		if !validResources[res] || res == "events" {
			respond(m.ID, nil, fmt.Errorf("unsupported resource %q", res))
			return
		}
		text, err := azureDescribe(ctx, az, res, m.Namespace, m.Name)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		respond(m.ID, map[string]any{"text": capText([]byte(text), 60000)}, nil)
	case "logs":
		text, err := azureLogs(ctx, az, m.Namespace, m.Name, m.Container)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		respond(m.ID, map[string]any{"text": capText([]byte(text), 60000)}, nil)
	case "run":
		text, err := azureRunKubectlCmd(ctx, az, m.Args)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		respond(m.ID, map[string]any{"text": capText([]byte(text), 60000)}, nil)
	default:
		respond(m.ID, nil, errors.New("unknown op"))
	}
}
