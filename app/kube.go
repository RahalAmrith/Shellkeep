package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"shellkeep/internal/azcli"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/crypto/ssh"
)

const kubeCmdTimeout = 15 * time.Second

var validResources = map[string]bool{"pods": true, "deployments": true, "services": true, "nodes": true, "events": true}

// shQuote makes a value safe to splice into a remote shell command line (single-quoted,
// embedded quotes escaped). Every non-literal token in a kubectl command must go through this.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func ctxFlag(kubeContext string) string {
	if kubeContext == "" {
		return ""
	}
	return " --context=" + shQuote(kubeContext)
}

// runKubectl runs a one-off remote command over its own channel on the shared connection and
// returns trimmed stdout, or a friendly error built from stderr.
func runKubectl(ctx context.Context, leaf *ssh.Client, cmd string) ([]byte, error) {
	ss, err := leaf.NewSession()
	if err != nil {
		return nil, fmt.Errorf("cannot open session: %v", err)
	}
	defer ss.Close()
	var stdout, stderr bytes.Buffer
	ss.Stdout = &stdout
	ss.Stderr = &stderr
	done := make(chan error, 1)
	go func() { done <- ss.Run(cmd) }()
	select {
	case err := <-done:
		if err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			return nil, errors.New(msg)
		}
		return stdout.Bytes(), nil
	case <-ctx.Done():
		ss.Close()
		return nil, ctx.Err()
	}
}

// classifyUnavailable turns a failed first kubectl call into a short, honest reason. It only
// describes what was actually tried: kubectl on this remote host.
func classifyUnavailable(err error) string {
	m := strings.ToLower(err.Error())
	switch {
	case strings.Contains(m, "command not found") || strings.Contains(m, "not found") && strings.Contains(m, "kubectl"):
		return "kubectl isn't installed on this host."
	case strings.Contains(m, "refused") || strings.Contains(m, "unable to connect") || strings.Contains(m, "no configuration") || strings.Contains(m, "couldn't get current server") || strings.Contains(m, "no such host") || strings.Contains(m, "timeout"):
		return "kubectl is installed, but no cluster is configured on this host (check kubeconfig/context)."
	case strings.Contains(m, "you must be logged in") || strings.Contains(m, "forbidden") || strings.Contains(m, "unauthorized"):
		return "kubectl is configured, but the current credentials were rejected by the cluster."
	default:
		return "kubectl isn't available on this host."
	}
}

// ---- display DTOs sent to the frontend ----

type KubePod struct {
	Name       string   `json:"name"`
	Namespace  string   `json:"namespace"`
	Ready      string   `json:"ready"`
	Status     string   `json:"status"`
	Restarts   int      `json:"restarts"`
	Node       string   `json:"node"`
	Containers []string `json:"containers"`
	CreatedAt  int64    `json:"createdAt"`
}
type KubeDeployment struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Ready     string `json:"ready"`
	UpToDate  int    `json:"upToDate"`
	Available int    `json:"available"`
	CreatedAt int64  `json:"createdAt"`
}
type KubeService struct {
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	Type       string `json:"type"`
	ClusterIP  string `json:"clusterIP"`
	ExternalIP string `json:"externalIP"`
	Ports      string `json:"ports"`
	CreatedAt  int64  `json:"createdAt"`
}
type KubeNode struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Roles     string `json:"roles"`
	Version   string `json:"version"`
	CPU       string `json:"cpu"`
	Memory    string `json:"memory"`
	CreatedAt int64  `json:"createdAt"`
}
type KubeEvent struct {
	Type     string `json:"type"`
	Reason   string `json:"reason"`
	Object   string `json:"object"`
	Message  string `json:"message"`
	Count    int    `json:"count"`
	LastSeen int64  `json:"lastSeen"`
}

// ---- raw kubectl -o json shapes (only the fields we use) ----

type rawMeta struct {
	Name              string            `json:"name"`
	Namespace         string            `json:"namespace"`
	CreationTimestamp time.Time         `json:"creationTimestamp"`
	DeletionTimestamp *time.Time        `json:"deletionTimestamp"`
	Labels            map[string]string `json:"labels"`
}

type rawPod struct {
	Metadata rawMeta `json:"metadata"`
	Spec     struct {
		NodeName   string `json:"nodeName"`
		Containers []struct {
			Name string `json:"name"`
		} `json:"containers"`
	} `json:"spec"`
	Status struct {
		Phase             string `json:"phase"`
		Reason            string `json:"reason"`
		ContainerStatuses []struct {
			Name         string `json:"name"`
			Ready        bool   `json:"ready"`
			RestartCount int    `json:"restartCount"`
			State        struct {
				Waiting *struct {
					Reason string `json:"reason"`
				} `json:"waiting"`
				Terminated *struct {
					Reason string `json:"reason"`
				} `json:"terminated"`
			} `json:"state"`
		} `json:"containerStatuses"`
	} `json:"status"`
}

func podStatus(p rawPod) string {
	reason := p.Status.Phase
	if p.Status.Reason != "" {
		reason = p.Status.Reason
	}
	for _, cs := range p.Status.ContainerStatuses {
		if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
			reason = cs.State.Waiting.Reason
		} else if cs.State.Terminated != nil && cs.State.Terminated.Reason != "" {
			reason = cs.State.Terminated.Reason
		}
	}
	if p.Status.Phase == "Succeeded" {
		reason = "Completed"
	}
	if p.Metadata.DeletionTimestamp != nil {
		reason = "Terminating"
	}
	return reason
}

func toKubePod(p rawPod) KubePod {
	ready, max := 0, 0
	for _, cs := range p.Status.ContainerStatuses {
		if cs.Ready {
			ready++
		}
		if cs.RestartCount > max {
			max = cs.RestartCount
		}
	}
	names := make([]string, 0, len(p.Spec.Containers))
	for _, c := range p.Spec.Containers {
		names = append(names, c.Name)
	}
	return KubePod{
		Name: p.Metadata.Name, Namespace: p.Metadata.Namespace, Ready: fmt.Sprintf("%d/%d", ready, len(p.Spec.Containers)), Status: podStatus(p),
		Restarts: max, Node: p.Spec.NodeName, Containers: names, CreatedAt: p.Metadata.CreationTimestamp.Unix(),
	}
}

type rawDeploy struct {
	Metadata rawMeta `json:"metadata"`
	Spec     struct {
		Replicas *int32 `json:"replicas"`
	} `json:"spec"`
	Status struct {
		Replicas          int32 `json:"replicas"`
		UpdatedReplicas   int32 `json:"updatedReplicas"`
		AvailableReplicas int32 `json:"availableReplicas"`
		ReadyReplicas     int32 `json:"readyReplicas"`
	} `json:"status"`
}

func toKubeDeploy(d rawDeploy) KubeDeployment {
	want := int32(1)
	if d.Spec.Replicas != nil {
		want = *d.Spec.Replicas
	}
	return KubeDeployment{
		Name: d.Metadata.Name, Namespace: d.Metadata.Namespace, Ready: fmt.Sprintf("%d/%d", d.Status.ReadyReplicas, want),
		UpToDate: int(d.Status.UpdatedReplicas), Available: int(d.Status.AvailableReplicas), CreatedAt: d.Metadata.CreationTimestamp.Unix(),
	}
}

type rawService struct {
	Metadata rawMeta `json:"metadata"`
	Spec     struct {
		Type        string   `json:"type"`
		ClusterIP   string   `json:"clusterIP"`
		ExternalIPs []string `json:"externalIPs"`
		Ports       []struct {
			Port     int    `json:"port"`
			Protocol string `json:"protocol"`
			NodePort int    `json:"nodePort"`
		} `json:"ports"`
	} `json:"spec"`
	Status struct {
		LoadBalancer struct {
			Ingress []struct {
				IP       string `json:"ip"`
				Hostname string `json:"hostname"`
			} `json:"ingress"`
		} `json:"loadBalancer"`
	} `json:"status"`
}

func toKubeService(sv rawService) KubeService {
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
	return KubeService{
		Name: sv.Metadata.Name, Namespace: sv.Metadata.Namespace, Type: sv.Spec.Type, ClusterIP: sv.Spec.ClusterIP, ExternalIP: ext,
		Ports: strings.Join(ports, ","), CreatedAt: sv.Metadata.CreationTimestamp.Unix(),
	}
}

type rawNode struct {
	Metadata rawMeta `json:"metadata"`
	Status   struct {
		Conditions []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"conditions"`
		NodeInfo struct {
			KubeletVersion string `json:"kubeletVersion"`
		} `json:"nodeInfo"`
		Capacity map[string]string `json:"capacity"`
	} `json:"status"`
}

func toKubeNode(n rawNode) KubeNode {
	status := "NotReady"
	for _, c := range n.Status.Conditions {
		if c.Type == "Ready" && c.Status == "True" {
			status = "Ready"
		}
	}
	roles := make([]string, 0, 2)
	for k := range n.Metadata.Labels {
		if r, ok := strings.CutPrefix(k, "node-role.kubernetes.io/"); ok && r != "" {
			roles = append(roles, r)
		}
	}
	sort.Strings(roles)
	roleStr := strings.Join(roles, ",")
	if roleStr == "" {
		roleStr = "<none>"
	}
	return KubeNode{
		Name: n.Metadata.Name, Status: status, Roles: roleStr, Version: n.Status.NodeInfo.KubeletVersion,
		CPU: n.Status.Capacity["cpu"], Memory: n.Status.Capacity["memory"], CreatedAt: n.Metadata.CreationTimestamp.Unix(),
	}
}

type rawEvent struct {
	Type           string    `json:"type"`
	Reason         string    `json:"reason"`
	Message        string    `json:"message"`
	Count          int       `json:"count"`
	LastTimestamp  time.Time `json:"lastTimestamp"`
	FirstTimestamp time.Time `json:"firstTimestamp"`
	InvolvedObject struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"involvedObject"`
}

func toKubeEvent(e rawEvent) KubeEvent {
	last := e.LastTimestamp
	if last.IsZero() {
		last = e.FirstTimestamp
	}
	count := e.Count
	if count == 0 {
		count = 1
	}
	return KubeEvent{
		Type: e.Type, Reason: e.Reason, Object: e.InvolvedObject.Kind + "/" + e.InvolvedObject.Name,
		Message: e.Message, Count: count, LastSeen: last.Unix(),
	}
}

// ---- stream protocol ----

type kubeMsg struct {
	T             string `json:"t"` // open | reply | req
	ID            int    `json:"id"`
	HostID        string `json:"hostId"`
	Op            string `json:"op"`
	Context       string `json:"context"`
	Namespace     string `json:"namespace"`
	Resource      string `json:"resource"` // pods | deployments | services | nodes | events
	Name          string `json:"name"`
	Container     string `json:"container"`
	Reply         Reply  `json:"reply"`
	ResourceGroup string `json:"resourceGroup"` // azure-connect
	Cluster       string `json:"cluster"`       // azure-connect
	Subscription  string `json:"subscription"`  // azure-connect
	Args          string `json:"args"`          // run: everything after "kubectl "
}

func capText(b []byte, max int) string {
	s := strings.TrimSpace(string(b))
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

func kubeHandler(st *Store) application.StreamHandler {
	return func(c *application.StreamConn) {
		ctx, cancel := context.WithCancel(c.Context())
		defer cancel()
		var wmu sync.Mutex
		s := &session{ctx: ctx, cancel: cancel, replies: make(chan Reply, 4)}
		s.send = func(v any) { wmu.Lock(); c.SendJSON(v); wmu.Unlock() }
		var chain *Chain
		var azSess *azureSession
		defer func() {
			if chain != nil {
				chain.Close()
			}
			if azSess != nil {
				azSess.close()
			}
		}()
		// chainReady is a separate signal from "ready": it fires as soon as the SSH chain is
		// dialed, before the tier-1 kubectl probe even runs, so azure-connect/azure-clusters —
		// which must work even when tier-1 fails — have a proper happens-before edge for
		// reading `chain` instead of racing the "open" goroutine's unsynchronized write to it.
		chainReady := make(chan struct{})
		var chainReadyOnce sync.Once
		closeChainReady := func() { chainReadyOnce.Do(func() { close(chainReady) }) }
		ready := make(chan struct{})
		var readyOnce sync.Once
		closeReady := func() { readyOnce.Do(func() { close(ready) }) }
		respond := func(id int, data any, err error) {
			if err != nil {
				s.send(map[string]any{"t": "res", "id": id, "ok": false, "err": err.Error()})
				return
			}
			s.send(map[string]any{"t": "res", "id": id, "ok": true, "data": data})
		}
		run := func(cmd string) ([]byte, error) {
			cctx, done := context.WithTimeout(ctx, kubeCmdTimeout)
			defer done()
			return runKubectl(cctx, chain.Leaf, cmd)
		}
		for {
			var m kubeMsg
			if err := c.ReceiveJSON(&m); err != nil {
				return
			}
			switch m.T {
			case "open":
				go func(m kubeMsg) {
					hh, _ := st.Get(m.HostID)
					rec := st.ConnStart(hh, "kubernetes")
					ch, err := s.dialer(st).Dial(ctx, m.HostID)
					if err != nil {
						st.ConnEnd(rec, "failed", err.Error())
						s.send(map[string]any{"t": "error", "msg": err.Error()})
						return
					}
					go func() { <-ctx.Done(); st.ConnEnd(rec, "ok", "") }()
					chain = ch
					closeChainReady()
					out, err := run("kubectl get ns -o json" + ctxFlag(m.Context))
					if err != nil {
						s.send(map[string]any{"t": "unavailable", "reason": classifyUnavailable(err), "detail": capText([]byte(err.Error()), 2000)})
						return
					}
					var nsList struct {
						Items []struct {
							Metadata struct {
								Name string `json:"name"`
							} `json:"metadata"`
						} `json:"items"`
					}
					namespaces := []string{}
					if json.Unmarshal(out, &nsList) == nil {
						for _, it := range nsList.Items {
							namespaces = append(namespaces, it.Metadata.Name)
						}
					}
					curCtx, _ := run("kubectl config current-context")
					s.send(map[string]any{"t": "ready", "namespaces": namespaces, "currentContext": strings.TrimSpace(string(curCtx)), "source": "remote"})
					closeReady()
				}(m)
			case "reply":
				select {
				case s.replies <- m.Reply:
				default:
				}
			case "req":
				if m.Op == "azure-clusters" {
					go func(m kubeMsg) {
						azPath, err := azcli.Locate("")
						if err != nil {
							respond(m.ID, nil, err)
							return
						}
						cl, err := azureListClusters(ctx, azPath)
						if err != nil {
							respond(m.ID, nil, err)
							return
						}
						respond(m.ID, map[string]any{"clusters": cl}, nil)
					}(m)
					continue
				}
				if m.Op == "azure-connect" {
					go func(m kubeMsg) {
						select {
						case <-chainReady:
						default:
							respond(m.ID, nil, errors.New("not connected to the host yet"))
							return
						}
						if chain == nil {
							respond(m.ID, nil, errors.New("not connected to the host yet"))
							return
						}
						azPath, err := azcli.Locate("")
						if err != nil {
							respond(m.ID, nil, err)
							return
						}
						sess, namespaces, err := connectAzureSession(ctx, chain, filepath.Join(st.Dir, "tmp"), azPath, m.ResourceGroup, m.Cluster, m.Subscription)
						if err != nil {
							respond(m.ID, nil, err)
							return
						}
						azSess = sess
						closeReady()
						s.send(map[string]any{
							"t": "ready", "namespaces": namespaces, "currentContext": sess.label, "source": "azure",
							"resourceGroup": m.ResourceGroup, "cluster": m.Cluster, "subscription": m.Subscription,
						})
						respond(m.ID, map[string]any{"ok": true}, nil)
					}(m)
					continue
				}
				select {
				case <-ready:
				default:
					respond(m.ID, nil, errors.New("not connected yet"))
					continue
				}
				if azSess != nil {
					go handleKubeAzureReq(azSess, respond, m)
				} else {
					go handleKubeReq(run, respond, m)
				}
			}
		}
	}
}

func handleKubeReq(run func(string) ([]byte, error), respond func(int, any, error), m kubeMsg) {
	cf := ctxFlag(m.Context)
	switch m.Op {
	case "contexts":
		out, err := run("kubectl config get-contexts -o name")
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		lines := strings.Fields(strings.TrimSpace(string(out)))
		respond(m.ID, map[string]any{"contexts": lines}, nil)
	case "namespaces":
		out, err := run("kubectl get ns -o json" + cf)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		var nsList struct {
			Items []struct {
				Metadata struct {
					Name string `json:"name"`
				} `json:"metadata"`
			} `json:"items"`
		}
		json.Unmarshal(out, &nsList)
		names := make([]string, 0, len(nsList.Items))
		for _, it := range nsList.Items {
			names = append(names, it.Metadata.Name)
		}
		respond(m.ID, map[string]any{"namespaces": names}, nil)
	case "list":
		if !validResources[m.Resource] {
			respond(m.ID, nil, fmt.Errorf("unsupported resource %q", m.Resource))
			return
		}
		var nsFlag string
		switch {
		case m.Resource == "nodes":
			nsFlag = "" // cluster-scoped
		case m.Namespace == "":
			nsFlag = " -A"
		default:
			nsFlag = " -n " + shQuote(m.Namespace)
		}
		out, err := run("kubectl get " + m.Resource + nsFlag + cf + " -o json")
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		data, err := parseList(m.Resource, out)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		respond(m.ID, map[string]any{"items": data}, nil)
	case "describe":
		res := m.Resource
		if res == "" {
			res = "pods"
		}
		if !validResources[res] || res == "events" {
			respond(m.ID, nil, fmt.Errorf("unsupported resource %q", res))
			return
		}
		nsFlag := ""
		if res != "nodes" {
			nsFlag = " -n " + shQuote(m.Namespace)
		}
		out, err := run("kubectl describe " + res + " " + shQuote(m.Name) + nsFlag + cf)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		respond(m.ID, map[string]any{"text": capText(out, 60000)}, nil)
	case "logs":
		c := ""
		if m.Container != "" {
			c = " -c " + shQuote(m.Container)
		}
		out, err := run("kubectl logs " + shQuote(m.Name) + " -n " + shQuote(m.Namespace) + c + " --tail=300" + cf)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		respond(m.ID, map[string]any{"text": capText(out, 60000)}, nil)
	case "run":
		// Args is the user's own typed command line, run as-is (same trust level as them
		// having a terminal to this host already — which they do, one tab over).
		args := strings.TrimSpace(m.Args)
		if args == "" {
			respond(m.ID, nil, errors.New("empty command"))
			return
		}
		out, err := run("kubectl " + args + cf)
		if err != nil {
			respond(m.ID, nil, err)
			return
		}
		respond(m.ID, map[string]any{"text": capText(out, 60000)}, nil)
	default:
		respond(m.ID, nil, errors.New("unknown op"))
	}
}

func parseList(resource string, out []byte) (any, error) {
	switch resource {
	case "pods":
		var l struct {
			Items []rawPod `json:"items"`
		}
		if err := json.Unmarshal(out, &l); err != nil {
			return nil, err
		}
		items := make([]KubePod, 0, len(l.Items))
		for _, p := range l.Items {
			items = append(items, toKubePod(p))
		}
		return items, nil
	case "deployments":
		var l struct {
			Items []rawDeploy `json:"items"`
		}
		if err := json.Unmarshal(out, &l); err != nil {
			return nil, err
		}
		items := make([]KubeDeployment, 0, len(l.Items))
		for _, d := range l.Items {
			items = append(items, toKubeDeploy(d))
		}
		return items, nil
	case "services":
		var l struct {
			Items []rawService `json:"items"`
		}
		if err := json.Unmarshal(out, &l); err != nil {
			return nil, err
		}
		items := make([]KubeService, 0, len(l.Items))
		for _, sv := range l.Items {
			items = append(items, toKubeService(sv))
		}
		return items, nil
	case "nodes":
		var l struct {
			Items []rawNode `json:"items"`
		}
		if err := json.Unmarshal(out, &l); err != nil {
			return nil, err
		}
		items := make([]KubeNode, 0, len(l.Items))
		for _, n := range l.Items {
			items = append(items, toKubeNode(n))
		}
		return items, nil
	case "events":
		var l struct {
			Items []rawEvent `json:"items"`
		}
		if err := json.Unmarshal(out, &l); err != nil {
			return nil, err
		}
		items := make([]KubeEvent, 0, len(l.Items))
		for _, e := range l.Items {
			items = append(items, toKubeEvent(e))
		}
		sort.Slice(items, func(i, j int) bool { return items[i].LastSeen > items[j].LastSeen })
		return items, nil
	default:
		return nil, fmt.Errorf("unsupported resource %q", resource)
	}
}
