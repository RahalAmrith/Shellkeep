package main

import (
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
)

func main() {
	k, _ := ssh.ParsePrivateKey(func() []byte { b, _ := os.ReadFile("../keys/user2"); return b }())
	pub, _, _, _, _ := ssh.ParseAuthorizedKey(func() []byte { b, _ := os.ReadFile("../keys/user2-cert.pub"); return b }())
	cs, _ := ssh.NewCertSigner(pub.(*ssh.Certificate), k)
	for _, alg := range []string{"", ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA} {
		var s ssh.Signer = cs
		if alg != "" {
			s, _ = ssh.NewSignerWithAlgorithms(cs.(ssh.AlgorithmSigner), []string{alg})
		}
		c, err := ssh.Dial("tcp", "127.0.0.1:2202", &ssh.ClientConfig{User: "tester", Auth: []ssh.AuthMethod{ssh.PublicKeys(s)},
			HostKeyCallback: func(string, net.Addr, ssh.PublicKey) error { return nil }, Timeout: 20 * time.Second})
		if err != nil {
			fmt.Printf("alg=%q FAIL: %v\n", alg, err)
			continue
		}
		fmt.Printf("alg=%q OK server=%s\n", alg, c.ServerVersion())
		c.Close()
	}
}
