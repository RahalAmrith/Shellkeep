package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"time"

	"golang.org/x/crypto/ssh"
)

func main() {
	k, _ := os.ReadFile("../keys/user1")
	signer, _ := ssh.ParsePrivateKey(k)
	cfg := &ssh.ClientConfig{User: "tester", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: func(string, net.Addr, ssh.PublicKey) error { return nil }, Timeout: 5 * time.Second}
	c, err := ssh.Dial("tcp", "127.0.0.1:2201", cfg)
	if err != nil {
		panic(err)
	}
	interval, maxMiss := 2*time.Second, 3
	dropped := make(chan time.Time, 1)
	go func() { // keepalive loop
		miss := 0
		for range time.Tick(interval) {
			done := make(chan error, 1)
			go func() { _, _, e := c.SendRequest("keepalive@openssh.com", true, nil); done <- e }()
			select {
			case e := <-done:
				if e != nil {
					dropped <- time.Now()
					return
				}
				miss = 0
			case <-time.After(interval):
				miss++
				if miss >= maxMiss {
					dropped <- time.Now()
					return
				}
			}
		}
	}()
	waitErr := make(chan error, 1)
	go func() { waitErr <- c.Wait() }()
	time.Sleep(5 * time.Second)
	fmt.Println("healthy keepalives for 5s; now blackholing (docker pause s2-b1 = silent drop)")
	t0 := time.Now()
	exec.Command("docker", "pause", "s2-b1").Run()
	select {
	case t := <-dropped:
		fmt.Printf("keepalive detected drop after %v (interval %v x %d)\n", t.Sub(t0).Round(100*time.Millisecond), interval, maxMiss)
	case e := <-waitErr:
		fmt.Printf("Wait() returned after %v: %v\n", time.Since(t0).Round(100*time.Millisecond), e)
	case <-time.After(30 * time.Second):
		fmt.Println("NOT detected in 30s")
	}
	exec.Command("docker", "unpause", "s2-b1").Run()
	// second case: hard close (RST) via restart
	c2, _ := ssh.Dial("tcp", "127.0.0.1:2201", cfg)
	t1 := time.Now()
	go func() { time.Sleep(time.Second); exec.Command("docker", "kill", "s2-b1").Run() }()
	e := c2.Wait()
	fmt.Printf("hard kill: Wait() returned after %v: %v\n", time.Since(t1).Round(100*time.Millisecond), e)
}
