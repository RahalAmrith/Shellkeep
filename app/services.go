package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"context"
	"shellkeep/internal/azcli"
)

type HostService struct{ St *Store }

func (h *HostService) List() ([]HostDTO, error)             { return h.St.List() }
func (h *HostService) Save(in HostInput) (HostDTO, error)   { return h.St.Save(in) }
func (h *HostService) Delete(id string) error               { return h.St.Delete(id) }
func (h *HostService) Duplicate(id string) (HostDTO, error) { return h.St.Duplicate(id) }

type KnownHost struct {
	HostPort  string `json:"hostPort"`
	KeyType   string `json:"keyType"`
	FP        string `json:"fp"`
	FirstSeen int64  `json:"firstSeen"`
}

func (h *HostService) KnownHosts() ([]KnownHost, error) {
	rows, err := h.St.DB().Query(`SELECT hostport,keytype,fp,first_seen FROM known_hosts ORDER BY hostport`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KnownHost{}
	for rows.Next() {
		var k KnownHost
		rows.Scan(&k.HostPort, &k.KeyType, &k.FP, &k.FirstSeen)
		out = append(out, k)
	}
	return out, nil
}

func (h *HostService) ForgetKnownHost(hostPort, keyType string) error {
	_, err := h.St.DB().Exec(`DELETE FROM known_hosts WHERE hostport=? AND keytype=?`, hostPort, keyType)
	return err
}

type AppInfo struct {
	DataDir   string `json:"dataDir"`
	KeyInFile bool   `json:"masterKeyInFile"`
	Platform  string `json:"platform"`
	Home      string `json:"home"`
}

func (h *HostService) Info() AppInfo {
	home, _ := os.UserHomeDir()
	return AppInfo{DataDir: h.St.Dir, Home: home}
}

// ---- Local files (for the SFTP local pane) ----
type LocalService struct{}

func (LocalService) Home() string { h, _ := os.UserHomeDir(); return h }

func (LocalService) List(dir string) (map[string]any, error) {
	if strings.HasPrefix(dir, "~") {
		h, _ := os.UserHomeDir()
		dir = filepath.Join(h, dir[1:])
	}
	dir, _ = filepath.Abs(dir)
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(des))
	for _, d := range des {
		fi, err := d.Info()
		if err != nil {
			continue
		}
		out = append(out, FileEntry{Name: d.Name(), Size: fi.Size(), Mode: fi.Mode().String(), ModTime: fi.ModTime().Unix(), IsDir: d.IsDir(), IsLink: fi.Mode()&os.ModeSymlink != 0})
	}
	sortEntries(out)
	return map[string]any{"path": dir, "entries": out, "parent": filepath.Dir(dir)}, nil
}

// ---- Azure CLI status/login for the Entra option ----
type AzureService struct{ St *Store }

type AzStatus struct {
	Found    bool   `json:"found"`
	Version  string `json:"version"`
	SSHExt   string `json:"sshExt"`
	LoggedIn bool   `json:"loggedIn"`
	Cloud    string `json:"cloud"`
	Code     string `json:"code"`
	Detail   string `json:"detail"`
}

func (a *AzureService) Status() AzStatus {
	loc, err := azcli.Locate("")
	if err != nil {
		return AzStatus{Code: string(azcli.Missing), Detail: err.Error()}
	}
	iss := &azcli.Issuer{R: azcli.ExecRunner{Path: loc}}
	st, err := iss.Status(context.Background())
	out := AzStatus{Found: true, Version: st.Version, SSHExt: st.SSHExt, LoggedIn: st.LoggedIn, Cloud: st.Cloud}
	if err != nil {
		if e, ok := err.(*azcli.Error); ok {
			out.Code, out.Detail = string(e.Code), e.Detail
		} else {
			out.Code, out.Detail = "AZCLI_FAILED", err.Error()
		}
	}
	return out
}

// Login runs `az login` (opens the system browser); blocks until done (up to 5 min).
func (a *AzureService) Login() error {
	loc, err := azcli.Locate("")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	_, se, err := azcli.ExecRunner{Path: loc}.Run(ctx, "login", "--only-show-errors")
	if err != nil {
		return &azcli.Error{Code: azcli.Failed, Detail: strings.TrimSpace(string(se))}
	}
	return nil
}

func (a *AzureService) InstallSSHExtension() error {
	loc, err := azcli.Locate("")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	_, se, err := azcli.ExecRunner{Path: loc}.Run(ctx, "extension", "add", "--name", "ssh", "--only-show-errors")
	if err != nil {
		return &azcli.Error{Code: azcli.Failed, Detail: strings.TrimSpace(string(se))}
	}
	return nil
}

var _ = exec.Command
