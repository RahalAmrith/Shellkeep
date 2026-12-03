//go:build integration

package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

// Needs spikes/s2-chain/up.sh running (b1 key @127.0.0.1:2201 → b2 cert → target password).
func TestChainThroughStore(t *testing.T) {
	t.Setenv("SHELLKEEP_DATA_DIR", t.TempDir())
	st, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := filepath.Abs("../spikes/s2-chain/keys")
	b1, err := st.Save(HostInput{HostDTO: HostDTO{Label: "b1", Addr: "127.0.0.1", Port: 2201, User: "tester", Auth: "key", KeyPath: keys + "/user1"}})
	if err != nil {
		t.Fatal(err)
	}
	tgt, err := st.Save(HostInput{HostDTO: HostDTO{Label: "target", Addr: "s2-target", Port: 22, User: "tester", Auth: "password", Jump: []string{b1.ID}}, Secret: "spikepass"})
	if err != nil {
		t.Fatal(err)
	}
	if !tgt.HasSecret {
		t.Fatal("secret not stored")
	}
	// DTO must not leak secret
	// delete protection
	if err := st.Delete(b1.ID); err == nil || !strings.Contains(err.Error(), "target") {
		t.Fatalf("delete of jump host must be refused, got %v", err)
	}
	// loop protection
	if _, err := st.Save(HostInput{HostDTO: HostDTO{ID: b1.ID, Label: "b1", Addr: "127.0.0.1", Port: 2201, User: "tester", Auth: "key", KeyPath: keys + "/user1", Jump: []string{tgt.ID}}}); err == nil {
		t.Fatal("jump loop accepted")
	}

	var prompts []string
	d := &Dialer{St: st, Progress: func(Progress) {}, Ask: func(p Prompt) (Reply, error) {
		prompts = append(prompts, p.Kind)
		return Reply{Accept: p.Kind == "hostkey"}, nil
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ch, err := d.Dial(ctx, tgt.ID)
	if err != nil {
		t.Fatalf("dial: %v (prompts %v)", err, prompts)
	}
	defer ch.Close()
	if len(prompts) != 2 {
		t.Fatalf("expected 2 host-key prompts (b1,target), got %v", prompts)
	}
	s, _ := ch.Leaf.NewSession()
	out, err := s.Output("whoami")
	if err != nil || strings.TrimSpace(string(out)) != "tester" {
		t.Fatalf("whoami: %q %v", out, err)
	}
	cl, err := sftp.NewClient(ch.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	if fis, err := cl.ReadDir("/"); err != nil || len(fis) == 0 {
		t.Fatalf("sftp: %v", err)
	}
	// second dial: known hosts → no prompts
	prompts = nil
	ch2, err := d.Dial(ctx, tgt.ID)
	if err != nil || len(prompts) != 0 {
		t.Fatalf("redial: %v prompts=%v", err, prompts)
	}
	ch2.Close()
	// tampered host key must block: change stored fp bytes
	st.DB().Exec(`UPDATE known_hosts SET key=x'00' WHERE hostport='127.0.0.1:2201'`)
	if _, err := d.Dial(ctx, tgt.ID); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("changed host key must block, got %v", err)
	}
	_ = os.Stdout
}

func TestForwardAndSnippets(t *testing.T) {
	t.Setenv("SHELLKEEP_DATA_DIR", t.TempDir())
	st, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := filepath.Abs("../spikes/s2-chain/keys")
	b1, _ := st.Save(HostInput{HostDTO: HostDTO{Label: "b1", Addr: "127.0.0.1", Port: 2201, User: "tester", Auth: "key", KeyPath: keys + "/user1"}})
	// trust host key up front (forwards never prompt)
	d := &Dialer{St: st, Progress: func(Progress) {}, Ask: func(p Prompt) (Reply, error) { return Reply{Accept: true}, nil }}
	ch, err := d.Dial(context.Background(), b1.ID)
	if err != nil {
		t.Fatal(err)
	}
	ch.Close()

	st.seedSnippets()
	sn, err := st.ListSnippets()
	if err != nil || len(sn) < 5 {
		t.Fatalf("starter snippets missing: %v %d", err, len(sn))
	}
	s2, err := st.SaveSnippet(Snippet{Name: "x", Body: "sudo reboot", Tags: []string{"a", "b"}})
	if err != nil || len(s2.Danger) == 0 {
		t.Fatalf("danger not flagged: %v", err)
	}

	fw := &ForwardService{St: st}
	if err := fw.init(); err != nil {
		t.Fatal(err)
	}
	r, err := fw.Save(ForwardRule{Name: "ssh-via-b1", Kind: "L", HostID: b1.ID, BindPort: 22022, DestHost: "s2-target", DestPort: 22})
	if err != nil {
		t.Fatal(err)
	}
	if err := fw.Start(r.ID); err != nil {
		t.Fatal(err)
	}
	c, err := net.DialTimeout("tcp", "127.0.0.1:22022", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 64)
	n, _ := c.Read(buf)
	c.Close()
	if !strings.HasPrefix(string(buf[:n]), "SSH-2.0-") {
		t.Fatalf("no ssh banner through forward: %q", buf[:n])
	}
	list, _ := fw.List()
	if len(list) != 1 || list[0].State != "running" || list[0].Conns < 1 {
		t.Fatalf("state: %+v", list)
	}
	fw.Stop(r.ID)
	time.Sleep(200 * time.Millisecond)
	if _, err := net.DialTimeout("tcp", "127.0.0.1:22022", time.Second); err == nil {
		t.Fatal("listener still open after stop")
	}
}
