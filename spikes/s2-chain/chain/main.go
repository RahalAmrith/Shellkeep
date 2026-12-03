package main

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type hop struct {
	addr string
	auth []ssh.AuthMethod
}

var seen = map[string]string{} // in-memory TOFU for the spike only

func hk(hostname string, _ net.Addr, key ssh.PublicKey) error {
	fp := ssh.FingerprintSHA256(key)
	if old, ok := seen[hostname]; ok && old != fp {
		return fmt.Errorf("HOST KEY MISMATCH for %s", hostname)
	}
	seen[hostname] = fp
	return nil
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func certSigner(keyPath, certPath, alg string) ssh.Signer {
	k := must(ssh.ParsePrivateKey(must(os.ReadFile(keyPath))))
	pub, _, _, _, err := ssh.ParseAuthorizedKey(must(os.ReadFile(certPath)))
	if err != nil {
		panic(err)
	}
	cs := must(ssh.NewCertSigner(pub.(*ssh.Certificate), k))
	if alg != "" {
		as, ok := cs.(ssh.AlgorithmSigner)
		if !ok {
			panic("not algsigner")
		}
		return must(ssh.NewSignerWithAlgorithms(as, []string{alg}))
	}
	return cs
}

func main() {
	d := "../keys/"
	k1 := must(ssh.ParsePrivateKey(must(os.ReadFile(d + "user1"))))
	alg := os.Getenv("CERT_ALG") // "", rsa-sha2-256, rsa-sha2-512
	cert := certSigner(d+"user2", d+"user2-cert.pub", alg)
	hops := []hop{
		{"127.0.0.1:2201", []ssh.AuthMethod{ssh.PublicKeys(k1)}},
		{"s2-b2:22", []ssh.AuthMethod{ssh.PublicKeys(cert)}},
		{"s2-target:22", []ssh.AuthMethod{ssh.Password("spikepass")}},
	}
	var cur *ssh.Client
	var all []*ssh.Client
	for i, h := range hops {
		var conn net.Conn
		var err error
		if cur == nil {
			conn, err = (&net.Dialer{Timeout: 5 * time.Second}).Dial("tcp", h.addr)
		} else {
			conn, err = cur.Dial("tcp", h.addr)
		}
		if err != nil {
			fmt.Printf("hop %d dial %s: %v\n", i, h.addr, err)
			os.Exit(1)
		}
		cfg := &ssh.ClientConfig{User: "tester", Auth: h.auth, HostKeyCallback: hk, Timeout: 10 * time.Second}
		c, chans, reqs, err := ssh.NewClientConn(conn, h.addr, cfg)
		if err != nil {
			fmt.Printf("hop %d handshake %s: %v\n", i, h.addr, err)
			os.Exit(1)
		}
		cur = ssh.NewClient(c, chans, reqs)
		all = append(all, cur)
		fmt.Printf("hop %d OK %s server=%q\n", i, h.addr, string(c.ServerVersion()))
	}
	s := must(cur.NewSession())
	var out bytes.Buffer
	s.Stdout = &out
	if err := s.Run("whoami; hostname"); err != nil {
		panic(err)
	}
	fmt.Printf("exec: %q\n", out.String())
	sc := must(sftp.NewClient(cur))
	dir := os.Getenv("LSDIR")
	if dir == "" {
		dir = "/"
	}
	t0 := time.Now()
	fis := must(sc.ReadDir(dir))
	fmt.Printf("sftp ls %s -> %d entries in %v\n", dir, len(fis), time.Since(t0))
	sc.Close()
	for i := len(all) - 1; i >= 0; i-- {
		all[i].Close()
	}
}
