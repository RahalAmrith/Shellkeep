package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func init() { kdfOverride = &kdfParams{T: 1, MKiB: 64, P: 1} }

func newEng(t *testing.T) *Engine {
	t.Helper()
	return NewEngine(t.TempDir())
}

func TestVaultCreateLockUnlock(t *testing.T) {
	e := newEng(t)
	path := filepath.Join(t.TempDir(), "v.shellkeep")
	if err := e.Create(path, "short"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := e.Create(path, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	h, err := e.St.Save(HostInput{HostDTO: HostDTO{Label: "prod-secret-label", Addr: "10.9.8.7", User: "root", Auth: "password"}, Secret: "p@ssw0rd-NEEDLE"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Lock(); err != nil {
		t.Fatal(err)
	}
	// locked: every call fails cleanly
	if _, err := e.St.List(); err == nil || !strings.Contains(err.Error(), "VAULT_LOCKED") {
		t.Fatalf("locked store must fail with VAULT_LOCKED, got %v", err)
	}
	// nothing readable on disk
	raw, _ := os.ReadFile(path)
	for _, needle := range []string{"prod-secret-label", "10.9.8.7", "p@ssw0rd-NEEDLE", "root", "hosts"} {
		if bytes.Contains(raw, []byte(needle)) {
			t.Fatalf("plaintext %q found in vault file", needle)
		}
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("vault file mode %v", st.Mode())
	}
	if err := e.Unlock(path, "wrong password!!"); err == nil {
		t.Fatal("wrong password accepted")
	}
	if err := e.Unlock(path, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	got, err := e.St.Get(h.ID)
	if err != nil || got.Label != "prod-secret-label" || !got.HasSecret {
		t.Fatalf("data lost across lock/unlock: %+v %v", got, err)
	}
	if s, _ := e.St.Secret(h.ID); s != "p@ssw0rd-NEEDLE" {
		t.Fatalf("secret lost: %q", s)
	}
	// starter snippets seeded once, not duplicated after reload
	sn, _ := e.St.ListSnippets()
	if len(sn) != len(starterSnippets) {
		t.Fatalf("snippets %d want %d", len(sn), len(starterSnippets))
	}
	e.Lock()
}

func TestVaultAutoPersistAndChangePassword(t *testing.T) {
	e := newEng(t)
	path := filepath.Join(t.TempDir(), "v.shellkeep")
	if err := e.Create(path, "first password 1"); err != nil {
		t.Fatal(err)
	}
	e.St.Save(HostInput{HostDTO: HostDTO{Label: "a", Addr: "1.1.1.1", User: "u", Auth: "agent"}})
	if err := e.ChangePassword("not the password", "second password 2"); err == nil {
		t.Fatal("changed password with wrong current password")
	}
	if err := e.ChangePassword("first password 1", "second password 2"); err != nil {
		t.Fatal(err)
	}
	e.St.Save(HostInput{HostDTO: HostDTO{Label: "b", Addr: "2.2.2.2", User: "u", Auth: "agent"}})
	e.Save()
	e.Lock()
	if err := e.Unlock(path, "first password 1"); err == nil {
		t.Fatal("old password still works")
	}
	if err := e.Unlock(path, "second password 2"); err != nil {
		t.Fatal(err)
	}
	hs, _ := e.St.List()
	if len(hs) != 2 {
		t.Fatalf("hosts %d want 2", len(hs))
	}
	e.Lock()
}

func TestExportImportCredentialsOption(t *testing.T) {
	a := newEng(t)
	pa := filepath.Join(t.TempDir(), "a.shellkeep")
	a.Create(pa, "vault password A1")
	g, _ := a.St.SaveGroup(Group{Name: "Prod"})
	h, _ := a.St.Save(HostInput{HostDTO: HostDTO{Label: "web", Addr: "10.0.0.1", User: "u", Auth: "password", GroupID: g.ID, JumpMode: "inherit"}, Secret: "TOPSECRET"})
	hk, _ := a.St.Save(HostInput{HostDTO: HostDTO{Label: "keybox", Addr: "10.0.0.2", User: "u", Auth: "key", KeyMode: "paste"}, KeyData: "PASTEDKEYDATA"})
	a.St.SaveSnippet(Snippet{Name: "mine", Body: "uptime"})
	a.St.RecordKnown("10.0.0.1:22", "ssh-ed25519", "SHA256:x", []byte{1, 2, 3})
	vs := &VaultService{E: a}
	dir := t.TempDir()

	noCreds := filepath.Join(dir, "plain.shellkeep-export")
	if _, err := vs.Export(ExportOptions{Path: noCreds, Password: "bundle password 1"}); err != nil {
		t.Fatal(err)
	}
	withCreds := filepath.Join(dir, "creds.shellkeep-export")
	if _, err := vs.Export(ExportOptions{Path: withCreds, Password: "bundle password 2", IncludeCredentials: true, IncludeKnownHosts: true}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{noCreds, withCreds} {
		raw, _ := os.ReadFile(f)
		if bytes.Contains(raw, []byte("TOPSECRET")) || bytes.Contains(raw, []byte("10.0.0.1")) || bytes.Contains(raw, []byte("PASTEDKEYDATA")) {
			t.Fatalf("%s: plaintext in export file", f)
		}
	}
	a.Lock()

	// import into a brand-new vault on "another device"
	b := newEng(t)
	b.Create(filepath.Join(t.TempDir(), "b.shellkeep"), "vault password B1")
	vb := &VaultService{E: b}
	if _, err := vb.Import(noCreds, "wrong password!!", false); err == nil {
		t.Fatal("import with wrong password succeeded")
	}
	r, err := vb.Import(noCreds, "bundle password 1", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Counts["hosts"] != 2 || r.Counts["groups"] != 1 || r.Counts["known_hosts"] != 0 {
		t.Fatalf("counts %+v", r.Counts)
	}
	got, _ := b.St.Get(h.ID)
	if got.Label != "web" || got.HasSecret {
		t.Fatalf("no-credentials export leaked or lost data: %+v", got)
	}
	if gotk, _ := b.St.Get(hk.ID); gotk.HasKeyData {
		t.Fatalf("no-credentials export should drop key_data too: %+v", gotk)
	}
	if got.GroupID != g.ID || got.JumpMode != "inherit" {
		t.Fatalf("group link lost: %+v", got)
	}
	// idempotent
	r2, _ := vb.Import(noCreds, "bundle password 1", false)
	if r2.Counts["hosts"] != 0 || r2.Skipped["hosts"] != 2 {
		t.Fatalf("re-import should skip existing: %+v", r2)
	}
	// with credentials (overwrite) brings the password and host keys
	r3, err := vb.Import(withCreds, "bundle password 2", true)
	if err != nil {
		t.Fatal(err)
	}
	if r3.Counts["known_hosts"] != 1 {
		t.Fatalf("known hosts not imported: %+v", r3)
	}
	if s, _ := b.St.Secret(h.ID); s != "TOPSECRET" {
		t.Fatalf("credentials not imported: %q", s)
	}
	if d, _ := b.St.KeyData(hk.ID); d != "PASTEDKEYDATA" {
		t.Fatalf("pasted key data not imported: %q", d)
	}
	// command history never travels
	b.Lock()
}

func TestImportWholeVaultFile(t *testing.T) {
	a := newEng(t)
	pa := filepath.Join(t.TempDir(), "a.shellkeep")
	a.Create(pa, "vault password A1")
	h, _ := a.St.Save(HostInput{HostDTO: HostDTO{Label: "x", Addr: "9.9.9.9", User: "u", Auth: "password"}, Secret: "S3CRET"})
	a.Lock()
	b := newEng(t)
	b.Create(filepath.Join(t.TempDir(), "b.shellkeep"), "vault password B1")
	if _, err := (&VaultService{E: b}).Import(pa, "vault password A1", false); err != nil {
		t.Fatal(err)
	}
	if s, _ := b.St.Secret(h.ID); s != "S3CRET" {
		t.Fatalf("secret from another vault file not re-sealed: %q", s)
	}
}

func TestCreateWithoutPathPicksUniqueFile(t *testing.T) {
	e := newEng(t)
	if err := e.Create("", "first password 1"); err != nil {
		t.Fatal(err)
	}
	p1 := e.Path()
	e.Lock()
	if err := e.Create("", "second password 2"); err != nil {
		t.Fatal(err)
	}
	if e.Path() == p1 || filepath.Dir(e.Path()) != filepath.Dir(p1) {
		t.Fatalf("second vault must not overwrite the first: %s vs %s", p1, e.Path())
	}
	e.Lock()
	if err := e.Unlock(p1, "first password 1"); err != nil {
		t.Fatal("first vault damaged:", err)
	}
}
