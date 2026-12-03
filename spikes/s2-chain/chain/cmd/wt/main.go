package main

import (
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func dialChain() *ssh.Client {
	k, _ := os.ReadFile("../keys/user1")
	s1, _ := ssh.ParsePrivateKey(k)
	k2, _ := os.ReadFile("../keys/user2")
	s2, _ := ssh.ParsePrivateKey(k2)
	pub, _, _, _, _ := ssh.ParseAuthorizedKey(func() []byte { b, _ := os.ReadFile("../keys/user2-cert.pub"); return b }())
	cs, _ := ssh.NewCertSigner(pub.(*ssh.Certificate), s2)
	ok := func(string, net.Addr, ssh.PublicKey) error { return nil }
	cfgs := []*ssh.ClientConfig{
		{User: "tester", Auth: []ssh.AuthMethod{ssh.PublicKeys(s1)}, HostKeyCallback: ok},
		{User: "tester", Auth: []ssh.AuthMethod{ssh.PublicKeys(cs)}, HostKeyCallback: ok},
		{User: "tester", Auth: []ssh.AuthMethod{ssh.Password("spikepass")}, HostKeyCallback: ok},
	}
	addrs := []string{"127.0.0.1:2201", "s2-b2:22", "s2-target:22"}
	var cur *ssh.Client
	for i := range cfgs {
		var c net.Conn
		var err error
		if cur == nil {
			c, err = net.Dial("tcp", addrs[i])
		} else {
			c, err = cur.Dial("tcp", addrs[i])
		}
		if err != nil {
			panic(err)
		}
		cc, ch, rq, err := ssh.NewClientConn(c, addrs[i], cfgs[i])
		if err != nil {
			panic(err)
		}
		cur = ssh.NewClient(cc, ch, rq)
	}
	return cur
}


func main() {
	p := "/home/tester/big.bin"
	for _, c := range []int{16, 64, 128} {
		ssc := dialChain()
		cl, _ := sftp.NewClient(ssc, sftp.MaxConcurrentRequestsPerFile(c))
		r, _ := cl.Open(p)
		f, _ := os.Create("/tmp/wt.part")
		t := time.Now()
		n, err := r.WriteTo(f)
		el := time.Since(t)
		fmt.Printf("WriteTo maxConcurrent=%d: %d bytes %.1f MB/s err=%v\n", c, n, float64(n)/1048576/el.Seconds(), err)
		f.Close(); ssc.Close()
	}
	_ = sync.Mutex{}
}
