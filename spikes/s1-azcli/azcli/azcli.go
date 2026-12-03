// Package azcli drives the user's local Azure CLI to obtain short-lived Entra SSH
// certificates. No Entra app registration, no tokens handled here (ADR-0017).
package azcli

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// ---- typed errors (map to UX cards) ----
type Code string

const (
	Missing       Code = "AZCLI_MISSING"
	TooOld        Code = "AZCLI_TOO_OLD"
	ExtMissing    Code = "AZCLI_EXT_MISSING"
	LoginRequired Code = "ENTRA_LOGIN_REQUIRED"
	Timeout       Code = "AZCLI_TIMEOUT"
	Failed        Code = "AZCLI_FAILED"
)

type Error struct {
	Code   Code
	Detail string // sanitized stderr tail, shown under "Details"
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Detail }

func codeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// ---- Runner: the exec seam ----
type Runner interface {
	Run(ctx context.Context, args ...string) (stdout, stderr []byte, err error)
}

type ExecRunner struct{ Path string }

func (r ExecRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	name, full := r.Path, args
	if runtime.GOOS == "windows" && strings.HasSuffix(strings.ToLower(r.Path), ".cmd") {
		name, full = "cmd", append([]string{"/c", r.Path}, args...)
	}
	cmd := exec.CommandContext(ctx, name, full...)
	cmd.Env = append(os.Environ(), "AZURE_CORE_ONLY_SHOW_ERRORS=true", "AZURE_CORE_COLLECT_TELEMETRY=false")
	hideWindow(cmd)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	return so.Bytes(), se.Bytes(), err
}

// ---- Locator ----
// GUI apps start with a minimal PATH, so also probe well-known install dirs.
func Locate(override string) (string, error) {
	if override != "" {
		if _, err := os.Stat(override); err == nil {
			return override, nil
		}
		return "", &Error{Missing, "configured path not found: " + override}
	}
	if p, err := exec.LookPath("az"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{"/opt/homebrew/bin/az", "/usr/local/bin/az"}
	case "windows":
		for _, pf := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
			if pf != "" {
				cands = append(cands, filepath.Join(pf, "Microsoft SDKs", "Azure", "CLI2", "wbin", "az.cmd"))
			}
		}
	default:
		cands = []string{"/usr/bin/az", "/usr/local/bin/az", filepath.Join(home, ".local", "bin", "az")}
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", &Error{Missing, "Azure CLI (az) not found"}
}

// ---- classification of az failures ----
func classify(stderr []byte, err error, ctx context.Context) error {
	if ctx.Err() == context.DeadlineExceeded {
		return &Error{Timeout, "az did not finish in time"}
	}
	msg := tail(stderr)
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "az login") || strings.Contains(low, "please run 'az login'") || strings.Contains(low, "no subscription found") || strings.Contains(low, "aadsts70043") || strings.Contains(low, "interactive authentication is needed"):
		return &Error{LoginRequired, msg}
	case strings.Contains(low, "is misspelled or not recognized") || strings.Contains(low, "'ssh' is not in the") || strings.Contains(low, "not a known command"):
		return &Error{ExtMissing, msg}
	}
	return &Error{Failed, fmt.Sprintf("%v: %s", err, msg)}
}

func tail(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 600 {
		s = "…" + s[len(s)-600:]
	}
	return s
}

// ---- Status ----
type Status struct {
	Version     string
	SSHExt      string
	LoggedIn    bool
	Cloud       string
	TenantShort string // first 8 chars only; never log full identity
}

type Issuer struct {
	R       Runner
	TempDir string        // parent for 0700 temp dirs
	Timeout time.Duration // per az call
}

func (i *Issuer) ctx(parent context.Context) (context.Context, context.CancelFunc) {
	t := i.Timeout
	if t == 0 {
		t = 60 * time.Second
	}
	return context.WithTimeout(parent, t)
}

func (i *Issuer) Status(parent context.Context) (Status, error) {
	var st Status
	ctx, cancel := i.ctx(parent)
	defer cancel()
	out, se, err := i.R.Run(ctx, "version", "-o", "json")
	if err != nil {
		return st, classify(se, err, ctx)
	}
	var v struct {
		CLI string            `json:"azure-cli"`
		Ext map[string]string `json:"extensions"`
	}
	if json.Unmarshal(out, &v) != nil {
		return st, &Error{Failed, "unparseable az version output"}
	}
	st.Version, st.SSHExt = v.CLI, v.Ext["ssh"]
	if cmpVer(v.CLI, "2.22.1") < 0 {
		return st, &Error{TooOld, "az " + v.CLI + " < 2.22.1"}
	}
	if st.SSHExt == "" {
		return st, &Error{ExtMissing, "ssh extension not installed (az extension add --name ssh)"}
	}
	out, se, err = i.R.Run(ctx, "account", "show", "-o", "json")
	if err != nil {
		return st, classify(se, err, ctx)
	}
	var a struct {
		Env    string `json:"environmentName"`
		Tenant string `json:"tenantId"`
	}
	_ = json.Unmarshal(out, &a)
	st.LoggedIn, st.Cloud = true, a.Env
	if len(a.Tenant) >= 8 {
		st.TenantShort = a.Tenant[:8]
	}
	return st, nil
}

// Cert is the result of one issuance; Signer holds the private key (memory only).
type Cert struct {
	Cert   *ssh.Certificate
	Signer ssh.Signer
}

func (c *Cert) Principal() string {
	if len(c.Cert.ValidPrincipals) > 0 {
		return c.Cert.ValidPrincipals[0]
	}
	return ""
}

// IssueCert generates an RSA key in memory, hands only the public key to
// `az ssh cert` via ABSOLUTE paths in a 0700 temp dir, parses the result and
// deletes the dir.
func (i *Issuer) IssueCert(parent context.Context) (*Cert, error) {
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return nil, err
	}
	base := i.TempDir
	if base == "" {
		base = os.TempDir()
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(base, "azcert-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	dir, _ = filepath.Abs(dir)
	pubPath, certPath := filepath.Join(dir, "id.pub"), filepath.Join(dir, "id-cert.pub")
	if err := os.WriteFile(pubPath, ssh.MarshalAuthorizedKey(signer.PublicKey()), 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := i.ctx(parent)
	defer cancel()
	_, se, err := i.R.Run(ctx, "ssh", "cert", "--public-key-file", pubPath, "--file", certPath, "--only-show-errors")
	if err != nil {
		return nil, classify(se, err, ctx)
	}
	raw, err := os.ReadFile(certPath)
	if err != nil {
		return nil, &Error{Failed, "az reported success but wrote no certificate"}
	}
	pk, _, _, _, err := ssh.ParseAuthorizedKey(raw)
	if err != nil {
		return nil, &Error{Failed, "certificate not parseable: " + err.Error()}
	}
	cert, ok := pk.(*ssh.Certificate)
	if !ok {
		return nil, &Error{Failed, "az output is not an SSH certificate"}
	}
	if !bytes.Equal(cert.Key.Marshal(), signer.PublicKey().Marshal()) {
		return nil, &Error{Failed, "certificate does not match our public key"}
	}
	cs, err := ssh.NewCertSigner(cert, signer) // default alg negotiation (do NOT force rsa-sha2; S2b)
	if err != nil {
		return nil, err
	}
	return &Cert{Cert: cert, Signer: cs}, nil
}

// RenewAt = validBefore − 10 min (scheduler input; jitter added by caller).
func RenewAt(c *ssh.Certificate) time.Time {
	return time.Unix(int64(c.ValidBefore), 0).Add(-10 * time.Minute)
}

func cmpVer(a, b string) int {
	pa, pb := nums(a), nums(b)
	for k := 0; k < 3; k++ {
		if pa[k] != pb[k] {
			if pa[k] < pb[k] {
				return -1
			}
			return 1
		}
	}
	return 0
}
func nums(s string) [3]int {
	var o [3]int
	for k, p := range strings.SplitN(s, ".", 3) {
		fmt.Sscanf(p, "%d", &o[k])
	}
	return o
}
