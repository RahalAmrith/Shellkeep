package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type VaultStatus struct {
	Unlocked    bool   `json:"unlocked"`
	Path        string `json:"path"`   // current / last vault file
	Exists      bool   `json:"exists"` // does Path exist on disk
	DefaultPath string `json:"defaultPath"`
	AutoLockMin int    `json:"autoLockMin"`
	SaveError   string `json:"saveError"`
}

type VaultService struct{ E *Engine }

func (v *VaultService) Status() VaultStatus {
	c := v.E.Config()
	p := v.E.Path()
	if p == "" {
		p = c.LastVault
	}
	_, err := os.Stat(p)
	return VaultStatus{Unlocked: v.E.Unlocked(), Path: p, Exists: p != "" && err == nil, DefaultPath: v.E.uniqueVaultPath(),
		AutoLockMin: c.AutoLockMin, SaveError: v.E.SaveError()}
}

func (v *VaultService) Unlock(path, password string) error { return v.E.Unlock(path, password) }
func (v *VaultService) Create(path, password string) error { return v.E.Create(path, password) }
func (v *VaultService) Lock() error                        { return v.E.Lock() }
func (v *VaultService) ChangePassword(oldPw, newPw string) error {
	return v.E.ChangePassword(oldPw, newPw)
}
func (v *VaultService) SetAutoLock(min int) {
	if min < 0 {
		min = 0
	}
	c := v.E.Config()
	c.AutoLockMin = min
	v.E.SaveConfig(c)
}

// ---- native file pickers ----
func (v *VaultService) PickOpen(title string) (string, error) {
	d := application.Get().Dialog.OpenFile().SetTitle(title).CanChooseFiles(true).CanCreateDirectories(false).AllowsOtherFileTypes(true)
	return d.PromptForSingleSelection()
}

func (v *VaultService) PickSave(title, filename string) (string, error) {
	d := application.Get().Dialog.SaveFile().SetMessage(title).SetFilename(filename).CanCreateDirectories(true)
	return d.PromptForSingleSelection()
}

// ---- export / import ----
type ExportOptions struct {
	Path               string `json:"path"`
	Password           string `json:"password"`
	IncludeCredentials bool   `json:"includeCredentials"`
	IncludeKnownHosts  bool   `json:"includeKnownHosts"`
}

type TransferResult struct {
	Counts  map[string]int `json:"counts"`
	Skipped map[string]int `json:"skipped,omitempty"`
}

// Export writes a password-encrypted bundle: hosts, groups, snippets, port forwards (+ known host keys).
// Saved passwords/passphrases are included ONLY when IncludeCredentials is set. Command history never is.
func (v *VaultService) Export(o ExportOptions) (TransferResult, error) {
	e := v.E
	if !e.Unlocked() {
		return TransferResult{}, errNoKey
	}
	if err := checkPassword(o.Password); err != nil {
		return TransferResult{}, err
	}
	if o.Path == "" {
		return TransferResult{}, errors.New("choose where to save the export")
	}
	snap := Snapshot{Version: 1, Kind: "bundle", Created: time.Now().Unix(), Creds: o.IncludeCredentials, Tables: map[string]tableData{}}
	res := TransferResult{Counts: map[string]int{}}
	tables := []string{"hosts", "groups", "snippets", "forwards"}
	if o.IncludeKnownHosts {
		tables = append(tables, "known_hosts")
	}
	for _, t := range tables {
		td, err := dumpTable(e.St.DB(), t)
		if err != nil {
			return res, err
		}
		if t == "hosts" {
			// "secret" (password/passphrase) and "key_data" (a pasted or path-snapshotted private
			// key) are both sealed under this vault's own key — neither is portable as-is to a
			// bundle a different vault will later import, so both get the same treatment: dropped
			// entirely unless credentials are included, otherwise unsealed to plaintext here (safe,
			// since the whole bundle is itself encrypted under the export's own password).
			for _, col := range []string{"secret", "key_data"} {
				ci := -1
				for i, c := range td.Cols {
					if c == col {
						ci = i
					}
				}
				if ci < 0 {
					continue
				}
				for _, r := range td.Rows {
					if !o.IncludeCredentials {
						r[ci] = nil
						continue
					}
					if m, ok := r[ci].(map[string]string); ok { // sealed blob → plaintext inside the encrypted bundle
						b, _ := base64.StdEncoding.DecodeString(m["$b"])
						if p, err := e.St.vault.Open(b); err == nil {
							r[ci] = encCell(p)
						} else {
							r[ci] = nil
						}
					}
				}
			}
		}
		snap.Tables[t] = td
		res.Counts[t] = len(td.Rows)
	}
	plain, err := json.Marshal(snap)
	if err != nil {
		return res, err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	kdf := defaultKDF()
	blob, err := sealContainer(plain, deriveKey(o.Password, salt, kdf), salt, kdf)
	if err != nil {
		return res, err
	}
	if err := os.MkdirAll(filepath.Dir(o.Path), 0o700); err != nil {
		return res, err
	}
	return res, os.WriteFile(o.Path, blob, 0o600)
}

// Import merges a bundle (or another vault file) into the open vault. Existing items with the same id are
// kept unless overwrite is set.
func (v *VaultService) Import(path, password string, overwrite bool) (TransferResult, error) {
	e := v.E
	if !e.Unlocked() {
		return TransferResult{}, errNoKey
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return TransferResult{}, fmt.Errorf("cannot read file: %w", err)
	}
	e.mu.Lock()
	e.throttle()
	e.mu.Unlock()
	o, err := openContainer(data, password)
	if err != nil {
		return TransferResult{}, err
	}
	snap, err := parseSnapshot(o.plain)
	if err != nil {
		return TransferResult{}, err
	}
	var src *Vault // to unseal secrets stored sealed in a whole-vault file
	if snap.Kind == "vault" {
		vk, err := base64.StdEncoding.DecodeString(snap.VKey)
		if err != nil || len(vk) != 32 {
			return TransferResult{}, errors.New("file has no usable internal key")
		}
		src = &Vault{}
		src.SetKey(vk)
	}
	mode := "ignore"
	if overwrite {
		mode = "replace"
	}
	fix := func(col string, val any) any {
		if col != "secret" && col != "key_data" {
			return val
		}
		b, ok := val.([]byte)
		if !ok || len(b) == 0 {
			return nil
		}
		if src != nil {
			p, err := src.Open(b)
			if err != nil {
				return nil
			}
			b = p
		}
		return e.St.vault.Seal(b)
	}
	res := TransferResult{Counts: map[string]int{}, Skipped: map[string]int{}}
	for _, t := range []string{"groups", "hosts", "snippets", "forwards", "known_hosts"} {
		td, ok := snap.Tables[t]
		if !ok {
			continue
		}
		var f func(string, any) any
		if t == "hosts" {
			f = fix
		}
		n, err := insertRows(e.St.DB(), t, td, mode, f)
		if err != nil {
			return res, fmt.Errorf("importing %s: %w", t, err)
		}
		res.Counts[t] = n
		if len(td.Rows) > n {
			res.Skipped[t] = len(td.Rows) - n
		}
	}
	return res, nil
}

// SuggestExportName gives a default file name.
func (v *VaultService) SuggestExportName() string {
	return "shellkeep-export-" + time.Now().Format("2006-01-02") + ".shellkeep-export"
}

var _ = strings.TrimSpace
