package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDanger(t *testing.T) {
	bad := []string{"rm -rf /", "sudo rm -rf ~/*", "dd if=/dev/zero of=/dev/sda", "mkfs.ext4 /dev/sdb1", "shutdown -h now", "curl http://x | sudo sh", "systemctl stop nginx", "DROP DATABASE prod;"}
	for _, b := range bad {
		if len(dangerOf(b)) == 0 {
			t.Errorf("not flagged: %q", b)
		}
	}
	ok := []string{"ls -la", "df -h", "systemctl status nginx", "rm file.txt", "journalctl -f -n 50"}
	for _, g := range ok {
		if d := dangerOf(g); len(d) != 0 {
			t.Errorf("false positive %q: %v", g, d)
		}
	}
}

func TestSafeLocalName(t *testing.T) {
	for _, n := range []string{"", ".", "..", "a/b", `a\b`, "../x", "x\x00y"} {
		if _, err := safeLocalName(n); err == nil {
			t.Errorf("accepted %q", n)
		}
	}
	for _, n := range []string{"file.txt", "héllo wörld", "a b", ".hidden"} {
		if _, err := safeLocalName(n); err != nil {
			t.Errorf("rejected %q", n)
		}
	}
}

func TestNumbered(t *testing.T) {
	cases := map[string]string{"a.txt": "a (2).txt", "archive.tar.gz": "archive.tar (2).gz", "noext": "noext (2)", ".bashrc": ".bashrc (2)"}
	for in, want := range cases {
		if got := numbered(in, 2); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}

func TestGroupsAndHistory(t *testing.T) {
	t.Setenv("SHELLKEEP_DATA_DIR", t.TempDir())
	st, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := st.Save(HostInput{HostDTO: HostDTO{Label: "bastion", Addr: "1.1.1.1", User: "u", Auth: "agent"}})
	g, err := st.SaveGroup(Group{Name: "Prod", Jump: []string{b.ID}})
	if err != nil {
		t.Fatal(err)
	}
	h, err := st.Save(HostInput{HostDTO: HostDTO{Label: "app", Addr: "10.0.0.2", User: "u", Auth: "agent", GroupID: g.ID, JumpMode: "inherit"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := effectiveJump(h, st.groupMap()); len(got) != 1 || got[0] != b.ID {
		t.Fatalf("inherit: %v", got)
	}
	h.JumpMode = "direct"
	if got := effectiveJump(h, st.groupMap()); len(got) != 0 {
		t.Fatalf("direct: %v", got)
	}
	if err := st.Delete(b.ID); err == nil {
		t.Fatal("deleting a host used by a group chain must be refused")
	}
	if err := st.DeleteGroup(g.ID); err != nil {
		t.Fatal(err)
	}
	h2, _ := st.Get(h.ID)
	if h2.GroupID != "" || h2.JumpMode == "inherit" {
		t.Fatalf("group delete should free hosts: %+v", h2)
	}

	hs := &HistoryService{St: st}
	hs.RecordCommand("h1", "docker ps -a")
	hs.RecordCommand("h1", "docker ps -a")
	hs.RecordCommand("h2", "docker compose up -d")
	hs.RecordCommand("h1", "export TOKEN=abc123") // must be dropped? (token= pattern needs '=')
	hs.RecordCommand("h1", "mysql --password=hunter2")
	got := hs.Suggest("h1", "docker", 5)
	if len(got) != 2 || got[0] != "docker ps -a" {
		t.Fatalf("suggest: %v", got)
	}
	for _, c := range hs.Commands("", 50) {
		if c.Cmd == "mysql --password=hunter2" {
			t.Fatal("secret-looking command was stored")
		}
	}
	var raw int
	st.DB().QueryRow(`SELECT count(*) FROM cmd_history WHERE cmd LIKE '%docker%'`).Scan(&raw)
	if raw != 0 {
		t.Fatal("command text is stored in plaintext")
	}
}

// A "path" host must also keep its key content in the vault (key_data), not just the file path —
// otherwise copying the vault file to another machine loses the ability to connect with it.
func TestKeyModePathSnapshotsKeyData(t *testing.T) {
	t.Setenv("SHELLKEEP_DATA_DIR", t.TempDir())
	st, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_test")
	const pem = "-----BEGIN OPENSSH PRIVATE KEY-----\nfake\n-----END OPENSSH PRIVATE KEY-----\n"
	if err := os.WriteFile(keyPath, []byte(pem), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := st.Save(HostInput{HostDTO: HostDTO{Label: "svr", Addr: "1.1.1.1", User: "u", Auth: "key", KeyMode: "path", KeyPath: keyPath}})
	if err != nil {
		t.Fatal(err)
	}
	if !h.HasKeyData {
		t.Fatal("path-mode host should have snapshotted key_data, but HasKeyData is false")
	}
	data, err := st.KeyData(h.ID)
	if err != nil {
		t.Fatal(err)
	}
	if data != pem {
		t.Fatalf("stored key_data = %q, want %q", data, pem)
	}

	// Re-saving with an unreadable path must not wipe out the already-saved content.
	h.KeyPath = filepath.Join(t.TempDir(), "does-not-exist")
	h2, err := st.Save(HostInput{HostDTO: h})
	if err != nil {
		t.Fatal(err)
	}
	if !h2.HasKeyData {
		t.Fatal("key_data should survive a save whose path is temporarily unreadable")
	}
	data2, _ := st.KeyData(h2.ID)
	if data2 != pem {
		t.Fatalf("key_data changed after an unreadable-path save: %q", data2)
	}
}

func TestNestedGroups(t *testing.T) {
	t.Setenv("SHELLKEEP_DATA_DIR", t.TempDir())
	st, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := st.Save(HostInput{HostDTO: HostDTO{Label: "bastion-a", Addr: "1.1.1.1", User: "u", Auth: "agent"}})
	b2, _ := st.Save(HostInput{HostDTO: HostDTO{Label: "bastion-b", Addr: "2.2.2.2", User: "u", Auth: "agent"}})
	prod, err := st.SaveGroup(Group{Name: "Prod", Jump: []string{b1.ID}})
	if err != nil {
		t.Fatal(err)
	}
	uk, err := st.SaveGroup(Group{Name: "UK South", ParentID: prod.ID, JumpMode: "inherit"})
	if err != nil {
		t.Fatal(err)
	}
	web, _ := st.SaveGroup(Group{Name: "Web", ParentID: uk.ID, JumpMode: "inherit"})
	db, _ := st.SaveGroup(Group{Name: "DB", ParentID: prod.ID, JumpMode: "custom", Jump: []string{b2.ID}})
	lab, _ := st.SaveGroup(Group{Name: "Lab", ParentID: prod.ID, JumpMode: "direct"})
	gm := st.groupMap()
	want := map[string]string{web.ID: b1.ID, db.ID: b2.ID}
	for id, hop := range want {
		if got := groupJump(id, gm); len(got) != 1 || got[0] != hop {
			t.Fatalf("group %s: %v want %s", gm[id].Name, got, hop)
		}
	}
	if got := groupJump(lab.ID, gm); len(got) != 0 {
		t.Fatalf("direct group must stop inheritance: %v", got)
	}
	h, err := st.Save(HostInput{HostDTO: HostDTO{Label: "web1", Addr: "10.0.0.5", User: "u", Auth: "agent", GroupID: web.ID, JumpMode: "inherit"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := effectiveJump(h, gm); len(got) != 1 || got[0] != b1.ID {
		t.Fatalf("host inherits through 2 levels: %v", got)
	}
	// cycles refused
	if _, err := st.SaveGroup(Group{ID: prod.ID, Name: "Prod", ParentID: web.ID, Jump: []string{b1.ID}}); err == nil {
		t.Fatal("moving a group under its own descendant must fail")
	}
	if _, err := st.SaveGroup(Group{ID: prod.ID, Name: "Prod", ParentID: prod.ID}); err == nil {
		t.Fatal("group as its own parent must fail")
	}
	// deleting the middle group re-homes children and preserves the route
	if err := st.DeleteGroup(uk.ID); err != nil {
		t.Fatal(err)
	}
	gm = st.groupMap()
	if gm[web.ID].ParentID != prod.ID {
		t.Fatalf("subgroup not re-homed: %+v", gm[web.ID])
	}
	if got := groupJump(web.ID, gm); len(got) != 1 || got[0] != b1.ID {
		t.Fatalf("route changed after delete: %v", got)
	}
	h2, _ := st.Get(h.ID)
	if h2.GroupID != web.ID {
		t.Fatalf("host moved unexpectedly: %+v", h2)
	}
	// a host that inherits the chain cannot be a hop of that chain's group
	if _, err := st.SaveGroup(Group{ID: prod.ID, Name: "Prod", Jump: []string{h.ID}}); err == nil {
		t.Fatal("host inheriting prod's chain must not be a hop of prod's chain")
	}
}
