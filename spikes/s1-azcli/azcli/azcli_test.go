package azcli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// fakeAz imitates `az`: version/account JSON and `ssh cert` signing with a test CA.
type fakeAz struct {
	ca        ssh.Signer
	stderr    string
	failCert  bool
	sawAbs    bool
	ver       string
	ext       string
	lastDir   string
	slow      bool
}

func newFake() *fakeAz {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, _ := ssh.NewSignerFromKey(priv)
	return &fakeAz{ca: s, ver: "2.93.0", ext: `"ssh":"2.0.9"`}
}

func (f *fakeAz) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if f.slow {
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}
	switch args[0] {
	case "version":
		return []byte(`{"azure-cli":"` + f.ver + `","extensions":{` + f.ext + `}}`), nil, nil
	case "account":
		return []byte(`{"environmentName":"AzureCloud","tenantId":"8391eda7-3d0e-48ca-be85-d1006838c837"}`), nil, nil
	case "ssh":
		var pub, out string
		for i, a := range args {
			if a == "--public-key-file" {
				pub = args[i+1]
			}
			if a == "--file" {
				out = args[i+1]
			}
		}
		f.sawAbs = filepath.IsAbs(pub) && filepath.IsAbs(out)
		f.lastDir = filepath.Dir(pub)
		if f.failCert {
			return nil, []byte(f.stderr), errors.New("exit status 1")
		}
		raw, _ := os.ReadFile(pub)
		pk, _, _, _, _ := ssh.ParseAuthorizedKey(raw)
		c := &ssh.Certificate{Key: pk, CertType: ssh.UserCert, KeyId: "t", ValidPrincipals: []string{"user@example.com"},
			ValidAfter: uint64(time.Now().Add(-time.Minute).Unix()), ValidBefore: uint64(time.Now().Add(65 * time.Minute).Unix())}
		c.SignCert(rand.Reader, f.ca)
		os.WriteFile(out, ssh.MarshalAuthorizedKey(c), 0o600)
		return nil, nil, nil
	}
	return nil, nil, errors.New("unexpected")
}

func TestIssueCertOK(t *testing.T) {
	f := newFake()
	i := &Issuer{R: f, TempDir: t.TempDir()}
	c, err := i.IssueCert(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c.Principal() != "user@example.com" || !f.sawAbs {
		t.Fatalf("principal=%q abs=%v", c.Principal(), f.sawAbs)
	}
	if _, err := os.Stat(f.lastDir); !os.IsNotExist(err) {
		t.Fatal("temp dir not removed")
	}
	if d := time.Until(RenewAt(c.Cert)); d < 50*time.Minute || d > 56*time.Minute {
		t.Fatalf("renew in %v", d)
	}
}

func TestErrorClassification(t *testing.T) {
	cases := map[string]Code{
		"ERROR: Please run 'az login' to setup account.":     LoginRequired,
		"ERROR: 'ssh' is misspelled or not recognized":        ExtMissing,
		"ERROR: boom":                                         Failed,
	}
	for msg, want := range cases {
		f := newFake()
		f.failCert, f.stderr = true, msg
		_, err := (&Issuer{R: f, TempDir: t.TempDir()}).IssueCert(context.Background())
		if codeOf(err) != want {
			t.Errorf("%q -> %v want %v", msg, codeOf(err), want)
		}
	}
}

func TestTimeout(t *testing.T) {
	f := newFake()
	f.slow = true
	_, err := (&Issuer{R: f, TempDir: t.TempDir(), Timeout: 50 * time.Millisecond}).IssueCert(context.Background())
	if codeOf(err) != Timeout {
		t.Fatalf("got %v", err)
	}
}

func TestStatusGates(t *testing.T) {
	f := newFake()
	st, err := (&Issuer{R: f}).Status(context.Background())
	if err != nil || !st.LoggedIn || st.TenantShort != "8391eda7" || strings.Contains(st.TenantShort, "-") {
		t.Fatalf("%+v %v", st, err)
	}
	f.ver = "2.20.0"
	if _, err := (&Issuer{R: f}).Status(context.Background()); codeOf(err) != TooOld {
		t.Fatalf("want TooOld got %v", err)
	}
	f = newFake()
	f.ext = ""
	if _, err := (&Issuer{R: f}).Status(context.Background()); codeOf(err) != ExtMissing {
		t.Fatalf("want ExtMissing got %v", err)
	}
}

func TestLocateOverrideMissing(t *testing.T) {
	if _, err := Locate("/nonexistent/az"); codeOf(err) != Missing {
		t.Fatal("expected Missing")
	}
}
