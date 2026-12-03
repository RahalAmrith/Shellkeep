package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/crypto/ssh"
)

const (
	hiWater = 256 << 10
	loWater = 64 << 10
)

// session helper shared by terminal & sftp streams: prompt round-trips.
type session struct {
	ctx     context.Context
	cancel  context.CancelFunc
	send    func(any)
	replies chan Reply
}

func (s *session) ask(p Prompt) (Reply, error) {
	s.send(map[string]any{"t": "prompt", "prompt": p})
	select {
	case r := <-s.replies:
		return r, nil
	case <-s.ctx.Done():
		return Reply{}, errors.New("cancelled")
	}
}

func (s *session) dialer(st *Store) *Dialer {
	return &Dialer{St: st, Ask: func(p Prompt) (Reply, error) {
		// the dialer assigns p.ID; reply routing is one-at-a-time so ID is informational
		return s.ask(p)
	}, Progress: func(p Progress) { s.send(map[string]any{"t": "hop", "hop": p}) }}
}

// Terminal stream. JS→Go: [0 input][1 ack u32][2 resize u16 cols,u16 rows][10 open json][11 reply json]
// Go→JS: [0 data][1 status json]
func termHandler(st *Store) application.StreamHandler {
	return func(c *application.StreamConn) {
		ctx, cancel := context.WithCancel(c.Context())
		defer cancel()
		s := &session{ctx: ctx, cancel: cancel, replies: make(chan Reply, 4)}
		s.send = func(v any) { b, _ := json.Marshal(v); c.Send(append([]byte{1}, b...)) }

		var mu sync.Mutex
		cond := sync.NewCond(&mu)
		unacked := 0
		var stdin interface{ Write([]byte) (int, error) }
		var sshSess *ssh.Session
		var cols, rows uint16 = 80, 24
		started := false
		defer func() { mu.Lock(); cond.Broadcast(); mu.Unlock() }()

		run := func(hostID string) {
			hh, _ := st.Get(hostID)
			rec := st.ConnStart(hh, "terminal")
			ch, err := s.dialer(st).Dial(ctx, hostID)
			if err != nil {
				st.ConnEnd(rec, "failed", err.Error())
				s.send(map[string]any{"t": "error", "msg": err.Error()})
				return
			}
			defer st.ConnEnd(rec, "ok", "")
			defer ch.Close()
			ss, err := ch.Leaf.NewSession()
			if err != nil {
				s.send(map[string]any{"t": "error", "msg": "cannot open session: " + friendly(err)})
				return
			}
			defer ss.Close()
			mu.Lock()
			c1, r1 := cols, rows
			mu.Unlock()
			if err := ss.RequestPty("xterm-256color", int(r1), int(c1), ssh.TerminalModes{ssh.ECHO: 1}); err != nil {
				s.send(map[string]any{"t": "error", "msg": "pty request failed: " + err.Error()})
				return
			}
			in, _ := ss.StdinPipe()
			out, _ := ss.StdoutPipe()
			ss.Stderr = writerFunc(func(b []byte) { c.Send(append([]byte{0}, b...)) })
			if err := ss.Shell(); err != nil {
				s.send(map[string]any{"t": "error", "msg": "shell failed: " + err.Error()})
				return
			}
			mu.Lock()
			stdin, sshSess = in, ss
			mu.Unlock()
			s.send(map[string]any{"t": "ready"})
			done := make(chan struct{})
			go func() {
				defer close(done)
				buf := make([]byte, 32<<10)
				for {
					mu.Lock()
					for unacked > hiWater && ctx.Err() == nil {
						cond.Wait()
					}
					mu.Unlock()
					n, err := out.Read(buf)
					if n > 0 {
						mu.Lock()
						unacked += n
						mu.Unlock()
						if c.Send(append([]byte{0}, buf[:n]...)) != nil {
							return
						}
					}
					if err != nil {
						return
					}
				}
			}()
			go func() { ss.Wait(); cancel() }()
			select {
			case <-done:
			case <-ctx.Done():
			}
			s.send(map[string]any{"t": "closed"})
		}

		for {
			m, err := c.Receive()
			if err != nil || len(m) == 0 {
				return
			}
			switch m[0] {
			case 0:
				mu.Lock()
				w := stdin
				mu.Unlock()
				if w != nil {
					w.Write(m[1:])
				}
			case 1:
				if len(m) >= 5 {
					mu.Lock()
					unacked -= int(binary.BigEndian.Uint32(m[1:5]))
					if unacked < loWater {
						cond.Broadcast()
					}
					mu.Unlock()
				}
			case 2:
				if len(m) >= 5 {
					mu.Lock()
					cols, rows = binary.BigEndian.Uint16(m[1:3]), binary.BigEndian.Uint16(m[3:5])
					ss := sshSess
					mu.Unlock()
					if ss != nil {
						ss.WindowChange(int(rows), int(cols))
					}
				}
			case 10:
				var o struct {
					HostID     string `json:"hostId"`
					Cols, Rows uint16
				}
				json.Unmarshal(m[1:], &o)
				mu.Lock()
				if o.Cols > 0 {
					cols, rows = o.Cols, o.Rows
				}
				mu.Unlock()
				if !started {
					started = true
					go run(o.HostID)
				}
			case 11:
				var r Reply
				if json.Unmarshal(m[1:], &r) == nil {
					select {
					case s.replies <- r:
					default:
					}
				}
			}
		}
	}
}

type writerFunc func([]byte)

func (f writerFunc) Write(b []byte) (int, error) { f(append([]byte(nil), b...)); return len(b), nil }
