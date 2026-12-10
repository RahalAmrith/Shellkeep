package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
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
