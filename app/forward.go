package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type ForwardRule struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // L | R | D
	HostID   string `json:"hostId"`
	BindAddr string `json:"bindAddr"`
	BindPort int    `json:"bindPort"`
	DestHost string `json:"destHost"`
	DestPort int    `json:"destPort"`
}

type ForwardDTO struct {
	ForwardRule
	State    string `json:"state"` // stopped | starting | running | error
	Err      string `json:"err,omitempty"`
	BytesIn  int64  `json:"bytesIn"`
	BytesOut int64  `json:"bytesOut"`
	Conns    int64  `json:"conns"`
}

type fwRun struct {
	cancel  context.CancelFunc
	state   string
	err     string
	in, out atomic.Int64
	conns   atomic.Int64
}

type ForwardService struct {
	St   *Store
	mu   sync.Mutex
	runs map[string]*fwRun
}

func (f *ForwardService) init() error {
	f.runs = map[string]*fwRun{}
	return nil
}

func (f *ForwardService) List() ([]ForwardDTO, error) {
	rows, err := f.St.DB().Query(`SELECT id,name,kind,host_id,bind_addr,bind_port,dest_host,dest_port FROM forwards ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ForwardDTO{}
	f.mu.Lock()
	defer f.mu.Unlock()
	for rows.Next() {
		var d ForwardDTO
		rows.Scan(&d.ID, &d.Name, &d.Kind, &d.HostID, &d.BindAddr, &d.BindPort, &d.DestHost, &d.DestPort)
		d.State = "stopped"
		if r := f.runs[d.ID]; r != nil {
			d.State, d.Err = r.state, r.err
			d.BytesIn, d.BytesOut, d.Conns = r.in.Load(), r.out.Load(), r.conns.Load()
		}
		out = append(out, d)
	}
	return out, nil
}

func (f *ForwardService) Save(r ForwardRule) (ForwardRule, error) {
	if r.Name == "" || r.HostID == "" {
		return r, errors.New("name and host are required")
	}
	if r.Kind != "L" && r.Kind != "R" && r.Kind != "D" {
		return r, errors.New("kind must be L, R or D")
	}
	if r.BindAddr == "" {
		r.BindAddr = "127.0.0.1"
	}
	if r.BindPort < 1 || r.BindPort > 65535 {
		return r, errors.New("bind port must be 1–65535")
	}
	if r.Kind != "D" && (r.DestHost == "" || r.DestPort < 1 || r.DestPort > 65535) {
		return r, errors.New("destination host and port are required")
	}
	if _, err := f.St.Get(r.HostID); err != nil {
		return r, errors.New("host not found")
	}
	if r.ID == "" {
		r.ID = newID()
		_, err := f.St.DB().Exec(`INSERT INTO forwards VALUES(?,?,?,?,?,?,?,?)`, r.ID, r.Name, r.Kind, r.HostID, r.BindAddr, r.BindPort, r.DestHost, r.DestPort)
		return r, err
	}
	f.Stop(r.ID)
	_, err := f.St.DB().Exec(`UPDATE forwards SET name=?,kind=?,host_id=?,bind_addr=?,bind_port=?,dest_host=?,dest_port=? WHERE id=?`, r.Name, r.Kind, r.HostID, r.BindAddr, r.BindPort, r.DestHost, r.DestPort, r.ID)
	return r, err
}

func (f *ForwardService) Delete(id string) error {
	f.Stop(id)
	_, err := f.St.DB().Exec(`DELETE FROM forwards WHERE id=?`, id)
	return err
}

func (f *ForwardService) Stop(id string) error {
	f.mu.Lock()
	r := f.runs[id]
	delete(f.runs, id)
	f.mu.Unlock()
	if r != nil {
		r.cancel()
	}
	return nil
}

func (f *ForwardService) Start(id string) error {
	var r ForwardRule
	err := f.St.DB().QueryRow(`SELECT id,name,kind,host_id,bind_addr,bind_port,dest_host,dest_port FROM forwards WHERE id=?`, id).Scan(&r.ID, &r.Name, &r.Kind, &r.HostID, &r.BindAddr, &r.BindPort, &r.DestHost, &r.DestPort)
	if err != nil {
		return errors.New("rule not found")
	}
	f.mu.Lock()
	if cur := f.runs[id]; cur != nil && (cur.state == "running" || cur.state == "starting") {
		f.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &fwRun{cancel: cancel, state: "starting"}
	f.runs[id] = run
	f.mu.Unlock()
	fail := func(e error) { f.mu.Lock(); run.state, run.err = "error", e.Error(); f.mu.Unlock() }

	d := &Dialer{St: f.St, Progress: func(Progress) {}, Ask: func(p Prompt) (Reply, error) {
		return Reply{}, fmt.Errorf("needs interaction (%s for %s): open a terminal to this host once, then start the forward", p.Kind, p.Host)
	}}
	// dial synchronously so the UI gets a real error
	dctx, dcancel := context.WithTimeout(ctx, 45*time.Second)
	chain, err := d.Dial(dctx, r.HostID)
	dcancel()
	if err != nil {
		fail(err)
		return err
	}
	var ln net.Listener
	bind := net.JoinHostPort(r.BindAddr, strconv.Itoa(r.BindPort))
	if r.Kind == "R" {
		ln, err = chain.Leaf.Listen("tcp", bind)
	} else {
		ln, err = net.Listen("tcp", bind)
	}
	if err != nil {
		chain.Close()
		fail(err)
		return err
	}
	f.mu.Lock()
	run.state = "running"
	f.mu.Unlock()
	go func() {
		<-ctx.Done()
		ln.Close()
		chain.Close()
	}()
	go func() {
		chain.Leaf.Wait()
		if ctx.Err() == nil {
			fail(errors.New("SSH connection lost"))
			cancel()
		}
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			run.conns.Add(1)
			go f.handle(ctx, run, chain, r, c)
		}
	}()
	return nil
}

func pipe(run *fwRun, a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	cp := func(dst, src net.Conn, ctr *atomic.Int64) {
		defer wg.Done()
		n, _ := io.Copy(dst, src)
		ctr.Add(n)
		if tc, ok := dst.(interface{ CloseWrite() error }); ok {
			tc.CloseWrite()
		} else {
			dst.Close()
		}
	}
	go cp(b, a, &run.out)
	go cp(a, b, &run.in)
	wg.Wait()
	a.Close()
	b.Close()
}

func (f *ForwardService) handle(ctx context.Context, run *fwRun, chain *Chain, r ForwardRule, c net.Conn) {
	defer c.Close()
	switch r.Kind {
	case "L":
		up, err := chain.Leaf.Dial("tcp", net.JoinHostPort(r.DestHost, strconv.Itoa(r.DestPort)))
		if err != nil {
			return
		}
		pipe(run, c, up)
	case "R":
		down, err := net.DialTimeout("tcp", net.JoinHostPort(r.DestHost, strconv.Itoa(r.DestPort)), 10*time.Second)
		if err != nil {
			return
		}
		pipe(run, c, down)
	case "D":
		host, port, err := socks5Handshake(c)
		if err != nil {
			return
		}
		up, err := chain.Leaf.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0}) // connection refused
			return
		}
		c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
		pipe(run, c, up)
	}
}

// Minimal SOCKS5: no-auth, CONNECT only.
func socks5Handshake(c net.Conn) (string, int, error) {
	c.SetDeadline(time.Now().Add(15 * time.Second))
	defer c.SetDeadline(time.Time{})
	h := make([]byte, 2)
	if _, err := io.ReadFull(c, h); err != nil || h[0] != 5 {
		return "", 0, errors.New("not socks5")
	}
	if _, err := io.ReadFull(c, make([]byte, h[1])); err != nil {
		return "", 0, err
	}
	c.Write([]byte{5, 0})
	r := make([]byte, 4)
	if _, err := io.ReadFull(c, r); err != nil || r[1] != 1 {
		c.Write([]byte{5, 7, 0, 1, 0, 0, 0, 0, 0, 0})
		return "", 0, errors.New("only CONNECT supported")
	}
	var host string
	switch r[3] {
	case 1:
		b := make([]byte, 4)
		io.ReadFull(c, b)
		host = net.IP(b).String()
	case 3:
		l := make([]byte, 1)
		io.ReadFull(c, l)
		b := make([]byte, l[0])
		io.ReadFull(c, b)
		host = string(b)
	case 4:
		b := make([]byte, 16)
		io.ReadFull(c, b)
		host = net.IP(b).String()
	default:
		return "", 0, errors.New("bad address type")
	}
	pb := make([]byte, 2)
	if _, err := io.ReadFull(c, pb); err != nil {
		return "", 0, err
	}
	return host, int(binary.BigEndian.Uint16(pb)), nil
}
