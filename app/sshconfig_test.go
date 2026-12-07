package main

import (
	"os"
	"testing"
)

const sampleCfg = `
Host bastion
  HostName bastion.example.com
  User ops
  Port 2222
  ProxyJump none

Host web db
  HostName %h.internal
  ProxyJump bastion
  IdentityFile "~/.ssh/id web"

Host multi
  HostName 10.0.0.9
  ProxyJump ops@hop1.example.com:2200,bastion

Host viacmd
  HostName 10.0.0.5
  ProxyCommand ssh -W %h:%p bastion

Host weird
  ProxyCommand nc -X 5 %h %p

Host *
  User deploy
  IdentityFile ~/.ssh/id_all

Host !skipme *.wild
Match host x
  User nope
Include other.conf
`

func TestSSHConfigImport(t *testing.T) {
	st, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	f := t.TempDir() + "/config"
	if err := writeFile(f, sampleCfg); err != nil {
		t.Fatal(err)
	}
	hs := &HostService{St: st}
	res, err := hs.ImportSSHConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	// bastion, web, db, multi, viacmd, weird + ad-hoc hop1
	if res.Imported != 7 {
		t.Fatalf("imported %d, notes %v", res.Imported, res.Notes)
	}
	all, _ := st.List()
	m := map[string]HostDTO{}
	for _, h := range all {
		m[h.Label] = h
	}
	b := m["bastion"]
	if b.Addr != "bastion.example.com" || b.Port != 2222 || b.User != "ops" || b.JumpMode != "direct" || b.Auth != "key" {
		t.Fatalf("bastion: %+v", b)
	}
	if w := m["web"]; w.Addr != "web.internal" || w.User != "deploy" || len(w.Jump) != 1 || w.Jump[0] != b.ID || w.KeyPath == "" {
		t.Fatalf("web: %+v", w)
	}
	if mu := m["multi"]; len(mu.Jump) != 2 || mu.Jump[1] != b.ID || m["hop1.example.com"].Port != 2200 || m["hop1.example.com"].User != "ops" {
		t.Fatalf("multi: %+v", mu)
	}
	if v := m["viacmd"]; len(v.Jump) != 1 || v.Jump[0] != b.ID {
		t.Fatalf("viacmd: %+v", v)
	}
	if len(m["weird"].Jump) != 0 {
		t.Fatalf("weird should be direct")
	}
	if len(res.Notes) < 3 { // weird ProxyCommand, Match, Include
		t.Fatalf("notes: %v", res.Notes)
	}
	// second import is a no-op
	r2, err := hs.ImportSSHConfig(f)
	if err != nil || r2.Imported != 0 || len(r2.Skipped) != 6 {
		t.Fatalf("re-import: %+v %v", r2, err)
	}
}

func writeFile(p, s string) error { return os.WriteFile(p, []byte(s), 0o600) }
