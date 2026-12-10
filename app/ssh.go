package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"shellkeep/internal/azcli"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Prompt is sent to the UI and answered via a reply; never contains secrets going out.
type Prompt struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // hostkey | hostkey-changed | password | passphrase
	Host   string `json:"host"`
	KeyTyp string `json:"keyType,omitempty"`
	FP     string `json:"fp,omitempty"`
	Old    string `json:"oldFp,omitempty"`
	Text   string `json:"text,omitempty"`
}
type Reply struct {
	ID     string `json:"id"`
	Accept bool   `json:"accept"`
	Value  string `json:"value"`
}
type Progress struct {
	Hop   int    `json:"hop"`
	Total int    `json:"total"`
	Name  string `json:"name"`
	State string `json:"state"` // connecting | ok | error
	Ms    int64  `json:"ms,omitempty"`
	Err   string `json:"err,omitempty"`
}

type Chain struct {
	Leaf    *ssh.Client
	clients []*ssh.Client
}

func (c *Chain) Close() {
	for i := len(c.clients) - 1; i >= 0; i-- {
		c.clients[i].Close()
	}
}

// Dialer connects through a host's jump chain. ask blocks for a UI reply.
type Dialer struct {
	St       *Store
	Ask      func(Prompt) (Reply, error)
	Progress func(Progress)
}

func (d *Dialer) resolve(id string, seen map[string]bool) ([]HostDTO, error) {
	h, err := d.St.Get(id)
	if err != nil {
		return nil, fmt.Errorf("host not found")
	}
	if seen[id] {
		return nil, errors.New("jump loop")
	}
	seen[id] = true
	var out []HostDTO
	for _, j := range effectiveJump(h, d.St.groupMap()) {
		sub, err := d.resolve(j, seen)
		if err != nil {
			return nil, err
		}
		out = append(out, sub...)
	}
	return append(out, h), nil
}

func (d *Dialer) Dial(ctx context.Context, hostID string) (*Chain, error) {
	hops, err := d.resolve(hostID, map[string]bool{})
	if err != nil {
		return nil, err
	}
	ch := &Chain{}
	var cur *ssh.Client
	for i, h := range hops {
		start := time.Now()
		d.Progress(Progress{Hop: i, Total: len(hops), Name: h.Label, State: "connecting"})
		addr := net.JoinHostPort(h.Addr, strconv.Itoa(h.Port))
		var conn net.Conn
		if cur == nil {
			conn, err = (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", addr)
		} else {
			conn, err = cur.Dial("tcp", addr)
		}
		if err != nil {
			ch.Close()
			e := hopErr(i, h, "connect", err)
			d.Progress(Progress{Hop: i, Total: len(hops), Name: h.Label, State: "error", Err: e.Error()})
			return nil, e
		}
		cfg, err := d.clientConfig(ctx, h)
		if err != nil {
			conn.Close()
			ch.Close()
			e := hopErr(i, h, "auth setup", err)
			d.Progress(Progress{Hop: i, Total: len(hops), Name: h.Label, State: "error", Err: e.Error()})
			return nil, e
		}
		c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
		if err != nil {
			conn.Close()
			ch.Close()
			e := hopErr(i, h, "handshake", err)
			d.Progress(Progress{Hop: i, Total: len(hops), Name: h.Label, State: "error", Err: e.Error()})
			return nil, e
		}
		cur = ssh.NewClient(c, chans, reqs)
		ch.clients = append(ch.clients, cur)
		d.Progress(Progress{Hop: i, Total: len(hops), Name: h.Label, State: "ok", Ms: time.Since(start).Milliseconds()})
	}
	ch.Leaf = cur
	d.St.Touch(hostID)
	return ch, nil
}

func hopErr(i int, h HostDTO, phase string, err error) error {
	return fmt.Errorf("hop %d (%s): %s failed: %s", i+1, h.Label, phase, friendly(err))
}

func friendly(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "unable to authenticate"):
		return "authentication was rejected (" + s + ")"
	case strings.Contains(s, "administratively prohibited"):
		return "the previous hop does not allow TCP forwarding (AllowTcpForwarding no)"
	case strings.Contains(s, "connection refused"):
		return "connection refused (is sshd running on that port?)"
	case strings.Contains(s, "no such host") || strings.Contains(s, "Name does not resolve"):
		return "host name does not resolve"
	}
	return s
}

func (d *Dialer) ask(p Prompt) (Reply, error) {
	p.ID = newID()
	r, err := d.Ask(p)
	return r, err
}

// readPrivateKeyFile resolves a possible "~/" prefix and reads the key file at path.
func readPrivateKeyFile(path string) ([]byte, error) {
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, path[2:])
	}
	return os.ReadFile(path)
}

func (d *Dialer) clientConfig(ctx context.Context, h HostDTO) (*ssh.ClientConfig, error) {
	cfg := &ssh.ClientConfig{User: h.User, Timeout: 15 * time.Second, HostKeyCallback: d.hostKeyCB(h)}
	cfg.HostKeyAlgorithms = d.St.preferredAlgs(hostPort(h))
	switch h.Auth {
	case "password":
		pw, _ := d.St.Secret(h.ID)
		tried := false
		cfg.Auth = []ssh.AuthMethod{
			ssh.PasswordCallback(func() (string, error) {
				if pw != "" && !tried {
					tried = true
					return pw, nil
				}
				r, err := d.ask(Prompt{Kind: "password", Host: h.Label, Text: "Password for " + h.User + "@" + h.Addr})
				if err != nil || !r.Accept {
					return "", errors.New("password entry cancelled")
				}
				return r.Value, nil
			}),
			ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
				ans := make([]string, len(qs))
				for i, q := range qs {
					r, err := d.ask(Prompt{Kind: "password", Host: h.Label, Text: q})
					if err != nil || !r.Accept {
						return nil, errors.New("cancelled")
					}
					ans[i] = r.Value
				}
				return ans, nil
			}),
		}
	case "key":
		var pem []byte
		keyLabel := h.KeyPath
		if h.KeyMode == "paste" {
			data, err := d.St.KeyData(h.ID)
			if err != nil || data == "" {
				return nil, errors.New("no private key saved for this host")
			}
			pem = []byte(data)
			keyLabel = "the saved private key"
		} else if b, ferr := readPrivateKeyFile(h.KeyPath); ferr == nil {
			pem = b
		} else if data, derr := d.St.KeyData(h.ID); derr == nil && data != "" {
			// The path isn't readable on this machine (e.g. a vault file copied from elsewhere) —
			// fall back to the copy saved at Save() time so the vault stays portable on its own.
			pem = []byte(data)
			keyLabel = "the saved private key (file " + h.KeyPath + " not found)"
		} else {
			return nil, fmt.Errorf("cannot read private key %q: %v", h.KeyPath, ferr)
		}
		signer, err := ssh.ParsePrivateKey(pem)
		var pm *ssh.PassphraseMissingError
		if errors.As(err, &pm) {
			pass, _ := d.St.Secret(h.ID)
			if pass == "" {
				r, aerr := d.ask(Prompt{Kind: "passphrase", Host: h.Label, Text: "Passphrase for " + keyLabel})
				if aerr != nil || !r.Accept {
					return nil, errors.New("passphrase entry cancelled")
				}
				pass = r.Value
			}
			signer, err = ssh.ParsePrivateKeyWithPassphrase(pem, []byte(pass))
		}
		if err != nil {
			return nil, fmt.Errorf("cannot use private key: %v", err)
		}
		cfg.Auth = []ssh.AuthMethod{ssh.PublicKeys(signer)}
	case "agent":
		sock := os.Getenv("SSH_AUTH_SOCK")
		if sock == "" {
			return nil, errors.New("SSH_AUTH_SOCK is not set (no ssh-agent running)")
		}
		cfg.Auth = []ssh.AuthMethod{ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
			c, err := net.Dial("unix", sock)
			if err != nil {
				return nil, err
			}
			return agent.NewClient(c).Signers()
		})}
	case "entra":
		loc, err := azcli.Locate("")
		if err != nil {
			return nil, err
		}
		iss := &azcli.Issuer{R: azcli.ExecRunner{Path: loc}, TempDir: filepath.Join(d.St.Dir, "tmp")}
		if _, err := iss.Status(ctx); err != nil {
			return nil, err
		}
		cert, err := iss.IssueCert(ctx)
		if err != nil {
			return nil, err
		}
		if cfg.User == "" {
			cfg.User = strings.ToLower(cert.Principal())
		}
		cfg.Auth = []ssh.AuthMethod{ssh.PublicKeys(cert.Signer)}
	}
	return cfg, nil
}

func hostPort(h HostDTO) string { return net.JoinHostPort(h.Addr, strconv.Itoa(h.Port)) }

func (s *Store) preferredAlgs(hp string) []string {
	rows, err := s.DB().Query(`SELECT keytype FROM known_hosts WHERE hostport=?`, hp)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		rows.Scan(&t)
		switch t {
		case ssh.KeyAlgoRSA:
			out = append(out, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256)
		default:
			out = append(out, t)
		}
	}
	return out
}

func (d *Dialer) hostKeyCB(h HostDTO) ssh.HostKeyCallback {
	hp := hostPort(h)
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		var oldKey []byte
		var oldFP string
		err := d.St.DB().QueryRow(`SELECT key, fp FROM known_hosts WHERE hostport=? AND keytype=?`, hp, key.Type()).Scan(&oldKey, &oldFP)
		if err == nil {
			if bytes.Equal(oldKey, key.Marshal()) {
				return nil
			}
			d.ask(Prompt{Kind: "hostkey-changed", Host: h.Label, KeyTyp: key.Type(), FP: fp, Old: oldFP,
				Text: "WARNING: the host key for " + hp + " has CHANGED. This could be a man-in-the-middle attack. Connection blocked."})
			return fmt.Errorf("host key for %s changed (was %s, now %s) — connection blocked", hp, oldFP, fp)
		}
		var n int
		d.St.DB().QueryRow(`SELECT count(*) FROM known_hosts WHERE hostport=?`, hp).Scan(&n)
		if n > 0 { // other key type known but this one differs → treat as changed
			return fmt.Errorf("host %s presented a different key type than previously trusted — connection blocked", hp)
		}
		r, aerr := d.ask(Prompt{Kind: "hostkey", Host: h.Label, KeyTyp: key.Type(), FP: fp, Text: "First connection to " + hp + ". Verify the fingerprint."})
		if aerr != nil || !r.Accept {
			return errors.New("host key not trusted by user")
		}
		_, e := d.St.DB().Exec(`INSERT OR REPLACE INTO known_hosts(hostport,keytype,fp,key,first_seen) VALUES(?,?,?,?,?)`, hp, key.Type(), fp, key.Marshal(), time.Now().UnixMilli())
		return e
	}
}
