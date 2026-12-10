package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestShQuote(t *testing.T) {
	cases := map[string]string{
		"pod-1":       "'pod-1'",
		"it's":        `'it'\''s'`,
		"":            "''",
		"a b":         "'a b'",
		"$(rm -rf /)": "'$(rm -rf /)'",
	}
	for in, want := range cases {
		if got := shQuote(in); got != want {
			t.Errorf("shQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCtxFlag(t *testing.T) {
	if ctxFlag("") != "" {
		t.Fatal("empty context must add no flag")
	}
	if got := ctxFlag("my ctx"); got != " --context='my ctx'" {
		t.Fatalf("got %q", got)
	}
}

func pod(t *testing.T, js string) rawPod {
	t.Helper()
	var p rawPod
	if err := json.Unmarshal([]byte(js), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPodStatus(t *testing.T) {
	running := pod(t, `{"status":{"phase":"Running","containerStatuses":[{"ready":true}]}}`)
	if got := podStatus(running); got != "Running" {
		t.Errorf("running pod status = %q", got)
	}

	crash := pod(t, `{"status":{"phase":"Running","containerStatuses":[{"ready":false,"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}}`)
	if got := podStatus(crash); got != "CrashLoopBackOff" {
		t.Errorf("crashlooping pod status = %q, want CrashLoopBackOff", got)
	}

	done := pod(t, `{"status":{"phase":"Succeeded"}}`)
	if got := podStatus(done); got != "Completed" {
		t.Errorf("succeeded pod status = %q, want Completed", got)
	}

	term := pod(t, `{"metadata":{"deletionTimestamp":"2024-01-01T00:00:00Z"},"status":{"phase":"Running"}}`)
	if got := podStatus(term); got != "Terminating" {
		t.Errorf("deleted pod status = %q, want Terminating", got)
	}
}

func TestToKubePod(t *testing.T) {
	p := pod(t, `{
		"metadata":{"name":"web-1","creationTimestamp":"1970-01-01T00:16:40Z"},
		"spec":{"containers":[{"name":"app"},{"name":"sidecar"}]},
		"status":{"phase":"Running","containerStatuses":[
			{"name":"app","ready":true,"restartCount":3},
			{"name":"sidecar","ready":false,"restartCount":7}
		]}
	}`)
	got := toKubePod(p)
	if got.Ready != "1/2" {
		t.Errorf("ready = %q, want 1/2", got.Ready)
	}
	if got.Restarts != 7 {
		t.Errorf("restarts = %d, want max 7", got.Restarts)
	}
	if len(got.Containers) != 2 || got.Containers[0] != "app" {
		t.Errorf("containers = %v", got.Containers)
	}
	if got.CreatedAt != 1000 {
		t.Errorf("createdAt = %d", got.CreatedAt)
	}
}

func TestToKubeNodeRoles(t *testing.T) {
	var n rawNode
	if err := json.Unmarshal([]byte(`{
		"metadata":{"name":"node-1","labels":{"node-role.kubernetes.io/control-plane":"","other":"x"}},
		"status":{"conditions":[{"type":"Ready","status":"True"}],"capacity":{"cpu":"4","memory":"16Gi"}}
	}`), &n); err != nil {
		t.Fatal(err)
	}
	got := toKubeNode(n)
	if got.Status != "Ready" {
		t.Errorf("status = %q", got.Status)
	}
	if got.Roles != "control-plane" {
		t.Errorf("roles = %q", got.Roles)
	}
	if got.CPU != "4" || got.Memory != "16Gi" {
		t.Errorf("capacity = %+v", got)
	}

	var plain rawNode
	plain.Metadata.Name = "node-2"
	if got := toKubeNode(plain); got.Roles != "<none>" || got.Status != "NotReady" {
		t.Errorf("plain node = %+v", got)
	}
}

func TestParseListPods(t *testing.T) {
	body := `{"items":[{"metadata":{"name":"a","creationTimestamp":"2024-01-01T00:00:00Z"},"spec":{"containers":[{"name":"c"}]},"status":{"phase":"Running","containerStatuses":[{"name":"c","ready":true,"restartCount":0}]}}]}`
	out, err := parseList("pods", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	pods, ok := out.([]KubePod)
	if !ok || len(pods) != 1 || pods[0].Name != "a" {
		t.Fatalf("got %+v", out)
	}
}

func TestParseListUnsupported(t *testing.T) {
	if _, err := parseList("secrets", []byte(`{}`)); err == nil {
		t.Fatal("expected error for unsupported resource")
	}
}

func TestClassifyUnavailable(t *testing.T) {
	cases := []struct{ err, want string }{
		{"bash: kubectl: command not found", "kubectl isn't installed on this host."},
		{`The connection to the server localhost:8080 was refused`, "kubectl is installed, but no cluster is configured on this host (check kubeconfig/context)."},
		{"Error from server (Forbidden): pods is forbidden", "kubectl is configured, but the current credentials were rejected by the cluster."},
		{"some other odd failure", "kubectl isn't available on this host."},
	}
	for _, c := range cases {
		if got := classifyUnavailable(errors.New(c.err)); got != c.want {
			t.Errorf("classifyUnavailable(%q) = %q, want %q", c.err, got, c.want)
		}
	}
}

func TestBuildExecCmd(t *testing.T) {
	cmd := buildExecCmd(kubeExecOpen{Pod: "web-1", Namespace: "prod", Container: "app", Context: "aks", Shell: "bash"})
	want := "kubectl exec -it 'web-1' -n 'prod' -c 'app' --context='aks' -- bash"
	if cmd != want {
		t.Fatalf("got %q, want %q", cmd, want)
	}
	// an unrecognised shell value falls back to sh, never passed through raw
	cmd2 := buildExecCmd(kubeExecOpen{Pod: "p", Namespace: "n", Shell: "; rm -rf /"})
	if !strings.HasSuffix(cmd2, "-- sh") {
		t.Fatalf("got %q, want fallback to sh", cmd2)
	}
}

func TestValidResourcesWhitelist(t *testing.T) {
	for _, r := range []string{"pods", "deployments", "services", "nodes", "events"} {
		if !validResources[r] {
			t.Errorf("%q should be a valid resource", r)
		}
	}
	if validResources["secrets"] || validResources["configmaps"] {
		t.Error("only the known read-only resource kinds should be listable")
	}
}
