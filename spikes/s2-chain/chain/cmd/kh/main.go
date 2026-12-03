package main

import (
	"fmt"
	"net"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func main() {
	cb, err := knownhosts.New("/tmp/kh_plain")
	if err != nil { panic(err) }
	a, _ := net.ResolveTCPAddr("tcp", "127.0.0.1:2201")
	c, err := ssh.Dial("tcp", "127.0.0.1:2201", &ssh.ClientConfig{User: "x", HostKeyCallback: cb, HostKeyAlgorithms: []string{"ssh-ed25519"}})
	_ = a
	fmt.Println("dial result (expect auth failure, NOT host key error):", err, c == nil)
	_, err = ssh.Dial("tcp", "127.0.0.1:2201", &ssh.ClientConfig{User: "x", HostKeyCallback: func(h string, r net.Addr, k ssh.PublicKey) error { e := cb("[127.0.0.1]:2201", r, k); return e }, HostKeyAlgorithms: []string{"rsa-sha2-256"}})
	fmt.Println("rsa key not in file ->", err)
}
