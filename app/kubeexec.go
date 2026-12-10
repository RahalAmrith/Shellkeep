package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/crypto/ssh"
)

// kubeExecHandler is a shell into a pod, via `kubectl exec -it` run on the remote host. It mirrors
// termHandler's framing and flow control exactly (see term.go); only how the remote command is
// built differs, so this stays a separate, self-contained stream rather than a shared abstraction
// over the already-verified interactive terminal path.
func kubeExecHandler(st *Store) application.StreamHandler {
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

		run := func(o kubeExecOpen) {
			hh, _ := st.Get(o.HostID)
			rec := st.ConnStart(hh, "kubernetes-exec")
			ch, err := s.dialer(st).Dial(ctx, o.HostID)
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
			if err := ss.Start(buildExecCmd(o)); err != nil {
				s.send(map[string]any{"t": "error", "msg": "exec failed: " + err.Error()})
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
				var o kubeExecOpen
				json.Unmarshal(m[1:], &o)
				mu.Lock()
				if o.Cols > 0 {
					cols, rows = o.Cols, o.Rows
				}
				mu.Unlock()
				if !started {
					started = true
					go run(o)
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

type kubeExecOpen struct {
	HostID     string `json:"hostId"`
	Context    string `json:"context"`
	Namespace  string `json:"namespace"`
	Pod        string `json:"pod"`
	Container  string `json:"container"`
	Shell      string `json:"shell"` // "bash" or "sh"
	Cols, Rows uint16
}

// buildExecCmd builds the remote `kubectl exec` invocation. Every dynamic value is shell-quoted
// (shQuote, kube.go); shell is restricted to a fixed pair of literals, never passed through raw.
func buildExecCmd(o kubeExecOpen) string {
	shell := "sh"
	if o.Shell == "bash" {
		shell = "bash"
	}
	cmd := "kubectl exec -it " + shQuote(o.Pod) + " -n " + shQuote(o.Namespace)
	if o.Container != "" {
		cmd += " -c " + shQuote(o.Container)
	}
	cmd += ctxFlag(o.Context) + " -- " + shell
	return cmd
}
