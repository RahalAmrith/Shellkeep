package main

import (
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
)

func ok(string, net.Addr, ssh.PublicKey) error { return nil }

func try(name, addr string, cfg *ssh.ClientConfig, via *ssh.Client) {
	var conn net.Conn
	var err error
	if via == nil {
		conn, err = net.DialTimeout("tcp", addr, 3*time.Second)
	} else {
		conn, err = via.Dial("tcp", addr)
	}
	if err != nil {
		fmt.Printf("[%s] dial: %T: %v\n", name, err, err)
		return
	}
	_, _, _, err = ssh.NewClientConn(conn, addr, cfg)
	fmt.Printf("[%s] handshake: %T: %v\n", name, err, err)
}

func main() {
	k, _ := os.ReadFile("../keys/user1")
	s, _ := ssh.ParsePrivateKey(k)
	base := func() *ssh.ClientConfig {
		return &ssh.ClientConfig{User: "tester", Auth: []ssh.AuthMethod{ssh.PublicKeys(s)}, HostKeyCallback: ok, Timeout: 5 * time.Second}
	}
	try("refused", "127.0.0.1:2299", base(), nil)
	c := base(); c.User = "nobody"
	try("auth-fail", "127.0.0.1:2201", c, nil)
	c = base(); c.Config.KeyExchanges = []string{"diffie-hellman-group1-sha1"}
	try("kex-mismatch", "127.0.0.1:2201", c, nil)
	c = base(); c.HostKeyAlgorithms = []string{"ssh-dss"}
	try("hostkey-alg-mismatch", "127.0.0.1:2201", c, nil)
	c = base(); c.HostKeyCallback = func(h string, _ net.Addr, k ssh.PublicKey) error {
		return fmt.Errorf("mismatch %s %s", h, ssh.FingerprintSHA256(k)[:12])
	}
	try("hostkey-reject", "127.0.0.1:2201", c, nil)
	b1, err := ssh.Dial("tcp", "127.0.0.1:2201", base())
	if err != nil {
		panic(err)
	}
	try("jump-to-closed-port", "s2-b2:2299", base(), b1)
	try("jump-unknown-host", "nonexistent-host:22", base(), b1)
}
