package main

import (
	"crypto/sha256"
	"fmt"
	"io"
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

func sha(path string) string {
	f, _ := os.Open(path)
	defer f.Close()
	h := sha256.New()
	io.Copy(h, f)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// ranged download of [off,end) into f with n parallel workers each owning its own sftp.Client
func get(conns int, size int64, path string, f *os.File, off int64, stopAt int64) int64 {
	var wg sync.WaitGroup
	cl := make([]*sftp.Client, conns)
	ssc := dialChain()
	for i := range cl {
		cl[i], _ = sftp.NewClient(ssc, sftp.MaxConcurrentRequestsPerFile(64))
	}
	chunk := (size - off + int64(conns) - 1) / int64(conns)
	var mu sync.Mutex
	var done int64
	for i := 0; i < conns; i++ {
		s, e := off+int64(i)*chunk, off+int64(i+1)*chunk
		if e > size {
			e = size
		}
		wg.Add(1)
		go func(c *sftp.Client, s, e int64) {
			defer wg.Done()
			r, err := c.Open(path)
			if err != nil {
				panic(err)
			}
			defer r.Close()
			r.Seek(s, io.SeekStart)
			buf := make([]byte, 256<<10)
			for s < e {
				n := int64(len(buf))
				if e-s < n {
					n = e - s
				}
				m, err := io.ReadFull(r, buf[:n])
				f.WriteAt(buf[:m], s)
				s += int64(m)
				mu.Lock()
				done += int64(m)
				d := done
				mu.Unlock()
				if stopAt > 0 && d >= stopAt {
					return
				}
				if err != nil {
					return
				}
			}
		}(cl[i], s, e)
	}
	wg.Wait()
	ssc.Close()
	return done
}

func main() {
	const size = 200 << 20
	p := "/home/tester/big.bin"
	for _, n := range []int{1, 2, 4} {
		f, _ := os.Create("/tmp/dl.part")
		t := time.Now()
		get(n, size, p, f, 0, 0)
		el := time.Since(t)
		f.Close()
		fmt.Printf("throughput conns=%d: %.1f MB/s (%v)\n", n, 200/el.Seconds(), el.Round(time.Millisecond))
	}
	// resume test: single stream stops ~50%, resume verifying tail
	f, _ := os.Create("/tmp/dl.part")
	get(1, size, p, f, 0, size/2)
	st, _ := f.Stat()
	have := st.Size()
	// we wrote only sequential from 0 so have==bytes written
	f.Close()
	// tail verify: re-read last 64KiB from remote, compare
	f, _ = os.OpenFile("/tmp/dl.part", os.O_RDWR, 0)
	ssc := dialChain()
	c, _ := sftp.NewClient(ssc)
	r, _ := c.Open(p)
	tail := int64(64 << 10)
	a, b := make([]byte, tail), make([]byte, tail)
	f.ReadAt(a, have-tail)
	r.ReadAt(b, have-tail)
	fmt.Printf("partial=%d bytes (%.0f%%), tail-verify match=%v\n", have, float64(have)*100/size, string(a) == string(b))
	ssc.Close()
	get(1, size, p, f, have, 0)
	f.Close()
	fmt.Println("final sha256:", sha("/tmp/dl.part"))
}
