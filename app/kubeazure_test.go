package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/client-go/tools/remotecommand"
)

func TestKubeconfigNeedsConvert(t *testing.T) {
	cases := map[string]bool{
		// Already exec-form (az writes this directly on newer clusters) — still needs convert,
		// to force `-l azurecli` over whatever (often interactive) default login mode az wrote.
		"users:\n- name: x\n  user:\n    exec:\n      command: kubelogin\n":   true,
		"users:\n- name: x\n  user:\n    auth-provider:\n      name: azure\n": true, // legacy form
		"users:\n- name: x\n  user:\n    client-certificate-data: abcd\n":     false,
	}
	for in, want := range cases {
		if got := kubeconfigNeedsConvert([]byte(in)); got != want {
			t.Errorf("kubeconfigNeedsConvert(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestIsBareKubelogin(t *testing.T) {
	cases := map[string]bool{
		"kubelogin":                true,
		"kubelogin.exe":            true,
		"/usr/local/bin/kubelogin": false,
		"/opt/homebrew/bin/az":     false,
		"":                         false,
	}
	for in, want := range cases {
		if got := isBareKubelogin(in); got != want {
			t.Errorf("isBareKubelogin(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestFixupExecProviderPathSetsAzOnPath(t *testing.T) {
	kl, err := locateKubelogin()
	if err != nil {
		t.Skip("kubelogin not installed on this machine")
	}
	azPath := "/opt/homebrew/bin/az"
	cfg := &rest.Config{ExecProvider: &clientcmdapi.ExecConfig{Command: "kubelogin"}}
	if err := fixupExecProviderPath(cfg, azPath); err != nil {
		t.Fatalf("fixupExecProviderPath: %v", err)
	}
	if cfg.ExecProvider.Command != kl {
		t.Errorf("Command = %q, want %q", cfg.ExecProvider.Command, kl)
	}
	var pathVal string
	for _, e := range cfg.ExecProvider.Env {
		if e.Name == "PATH" {
			pathVal = e.Value
		}
	}
	// Regression: kubelogin's own `-l azurecli` mode shells out to `az` on PATH, hitting the
	// same GUI-minimal-PATH problem one level deeper — the exec provider's env must contain
	// az's directory so that later lookup succeeds.
	if dir := filepath.Dir(azPath); !strings.Contains(pathVal, dir) {
		t.Errorf("exec provider PATH %q does not contain az's directory %q", pathVal, dir)
	}
}

// Regression: the real local kubectl binary (used by the "run a kubectl command" box, and by
// Describe/Logs' kubectl-preferred path) reads the kubeconfig file straight off disk — it never
// sees the in-memory *rest.Config fixups (resolved kubelogin path/PATH, or a tunnelled connection's
// local address and TLS server-name override). Without syncKubeconfigFile writing those back into
// the file, those subprocesses fail with "executable kubelogin not found" or try to reach the
// cluster directly instead of through the tunnel, even though the app's own client-go calls work.
func TestSyncKubeconfigFile(t *testing.T) {
	dir := t.TempDir()
	kcPath := filepath.Join(dir, "config")
	raw := `apiVersion: v1
kind: Config
current-context: aks
clusters:
- name: aks
  cluster:
    server: https://aks-real.example.com:443
contexts:
- name: aks
  context:
    cluster: aks
    user: aks-user
users:
- name: aks-user
  user:
    exec:
      apiVersion: client.authentication.k8s.io/v1beta1
      command: kubelogin
      args: ["get-token"]
`
	if err := os.WriteFile(kcPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &rest.Config{
		Host:            "https://127.0.0.1:54321",
		TLSClientConfig: rest.TLSClientConfig{ServerName: "aks-real.example.com"},
		ExecProvider: &clientcmdapi.ExecConfig{
			Command: "/opt/homebrew/bin/kubelogin",
			Args:    []string{"get-token"},
			Env:     []clientcmdapi.ExecEnvVar{{Name: "PATH", Value: "/opt/homebrew/bin:/usr/bin"}},
		},
	}
	if err := syncKubeconfigFile(kcPath, cfg); err != nil {
		t.Fatalf("syncKubeconfigFile: %v", err)
	}
	kc, err := clientcmd.LoadFromFile(kcPath)
	if err != nil {
		t.Fatal(err)
	}
	cl := kc.Clusters["aks"]
	if cl == nil {
		t.Fatal("cluster entry missing after sync")
	}
	if cl.Server != "https://127.0.0.1:54321" {
		t.Errorf("Server = %q, want the local tunnel address", cl.Server)
	}
	if cl.TLSServerName != "aks-real.example.com" {
		t.Errorf("TLSServerName = %q, want the real cluster hostname", cl.TLSServerName)
	}
	ai := kc.AuthInfos["aks-user"]
	if ai == nil || ai.Exec == nil {
		t.Fatal("authinfo/exec missing after sync")
	}
	if ai.Exec.Command != "/opt/homebrew/bin/kubelogin" {
		t.Errorf("exec command = %q, want the resolved absolute path", ai.Exec.Command)
	}
	found := false
	for _, e := range ai.Exec.Env {
		if e.Name == "PATH" && strings.Contains(e.Value, "/opt/homebrew/bin") {
			found = true
		}
	}
	if !found {
		t.Error("exec env on disk does not carry the PATH fixup")
	}
}

func TestLooksUnreachable(t *testing.T) {
	if looksUnreachable(nil) {
		t.Fatal("nil error should not look unreachable")
	}
	authErr := apierrors.NewUnauthorized("nope")
	if looksUnreachable(authErr) {
		t.Fatal("401 should not trigger a tunnel retry")
	}
	forbidden := apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "x", errors.New("no"))
	if looksUnreachable(forbidden) {
		t.Fatal("403 should not trigger a tunnel retry")
	}
	netErr := &net.DNSError{IsTimeout: true, Err: "timeout"}
	if !looksUnreachable(netErr) {
		t.Fatal("a net.Error should trigger a tunnel retry")
	}
	if !looksUnreachable(errors.New("dial tcp: i/o timeout")) {
		t.Fatal("timeout-shaped message should trigger a tunnel retry")
	}
	if !looksUnreachable(errors.New("dial tcp: connection refused")) {
		t.Fatal("connection refused should trigger a tunnel retry")
	}
	if looksUnreachable(errors.New("something else entirely")) {
		t.Fatal("unrecognized error should not trigger a tunnel retry")
	}
	// Regression: *url.Error always structurally implements net.Error (it has Timeout()/
	// Temporary() methods), regardless of the real cause — so a non-network failure wrapped
	// in one (e.g. a missing exec credential plugin, as net/http wraps RoundTrip errors)
	// must not be misclassified as "worth retrying over a tunnel".
	wrapped := &url.Error{Op: "Get", URL: "https://127.0.0.1:1/api/v1/namespaces", Err: errors.New("getting credentials: exec: executable kubelogin not found")}
	if looksUnreachable(wrapped) {
		t.Fatal("a url.Error wrapping a non-network failure must not look unreachable")
	}
}

func TestFromCorePod(t *testing.T) {
	p := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "default", CreationTimestamp: metav1.NewTime(time.Unix(1000, 0))},
		Spec: corev1.PodSpec{
			NodeName:   "node-1",
			Containers: []corev1.Container{{Name: "app"}, {Name: "sidecar"}},
		},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning,
			ContainerStatuses: []corev1.ContainerStatus{
				{Name: "app", Ready: true, RestartCount: 2},
				{Name: "sidecar", Ready: false, RestartCount: 5, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}},
			},
		},
	}
	d := fromCorePod(p)
	if d.Name != "web-1" || d.Namespace != "default" || d.Node != "node-1" {
		t.Fatalf("unexpected identity fields: %+v", d)
	}
	if d.Ready != "1/2" {
		t.Fatalf("ready = %q, want 1/2", d.Ready)
	}
	if d.Restarts != 5 {
		t.Fatalf("restarts = %d, want 5 (max across containers)", d.Restarts)
	}
	if d.Status != "CrashLoopBackOff" {
		t.Fatalf("status = %q, want CrashLoopBackOff (waiting reason overrides phase)", d.Status)
	}
	if len(d.Containers) != 2 {
		t.Fatalf("containers = %v", d.Containers)
	}
}

func TestFromCorePodCompletedAndTerminating(t *testing.T) {
	p := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}
	if got := fromCorePod(p).Status; got != "Completed" {
		t.Fatalf("succeeded phase should map to Completed, got %q", got)
	}
	now := metav1.NewTime(time.Now())
	p2 := corev1.Pod{ObjectMeta: metav1.ObjectMeta{DeletionTimestamp: &now}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	if got := fromCorePod(p2).Status; got != "Terminating" {
		t.Fatalf("a deletion timestamp should force Terminating, got %q", got)
	}
}

func TestAzureListUnsupportedResource(t *testing.T) {
	_, err := azureList(context.Background(), &azureSession{clientset: nil}, "configmaps", "")
	if err == nil {
		t.Fatal("expected an error for an unsupported resource")
	}
}

func TestAzError(t *testing.T) {
	err := errors.New("exit status 1")
	if got := azError([]byte("  ERROR: not logged in  \n"), err).Error(); got != "ERROR: not logged in" {
		t.Fatalf("azError should trim and prefer stderr, got %q", got)
	}
	if got := azError(nil, err).Error(); got != "exit status 1" {
		t.Fatalf("azError should fall back to err when stderr is empty, got %q", got)
	}
}

func TestChanSizeQueue(t *testing.T) {
	ch := make(chan remotecommand.TerminalSize, 1)
	ch <- remotecommand.TerminalSize{Width: 80, Height: 24}
	q := &chanSizeQueue{ch: ch}
	sz := q.Next()
	if sz == nil || sz.Width != 80 || sz.Height != 24 {
		t.Fatalf("Next() = %+v, want {80 24}", sz)
	}
	close(ch)
	if q.Next() != nil {
		t.Fatal("Next() on a closed channel should return nil")
	}
}

func TestSplitKubectlArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"get pods -A", []string{"get", "pods", "-A"}},
		{"  get   pods  ", []string{"get", "pods"}},
		{"label pod foo key=value", []string{"label", "pod", "foo", "key=value"}},
		{`label pods foo "key=value with space"`, []string{"label", "pods", "foo", "key=value with space"}},
		{`patch pod foo -p '{"spec":{"x":1}}'`, []string{"patch", "pod", "foo", "-p", `{"spec":{"x":1}}`}},
		{`get pods -l "app=\"web\""`, []string{"get", "pods", "-l", `app="web"`}},
		{"", nil},
		{"   ", nil},
	}
	for _, c := range cases {
		got, err := splitKubectlArgs(c.in)
		if err != nil {
			t.Errorf("splitKubectlArgs(%q) unexpected error: %v", c.in, err)
			continue
		}
		if len(got) != len(c.want) {
			t.Errorf("splitKubectlArgs(%q) = %#v, want %#v", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("splitKubectlArgs(%q) = %#v, want %#v", c.in, got, c.want)
				break
			}
		}
	}
	if _, err := splitKubectlArgs(`get pods -l "unterminated`); err == nil {
		t.Fatal("an unmatched quote should be an error")
	}
	if _, err := splitKubectlArgs(`get 'pods`); err == nil {
		t.Fatal("an unmatched single quote should be an error")
	}
}
