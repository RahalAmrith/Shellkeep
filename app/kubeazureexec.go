package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"path/filepath"
	"sync"

	"shellkeep/internal/azcli"

	"github.com/wailsapp/wails/v3/pkg/application"
	"k8s.io/client-go/tools/remotecommand"
)

// kubeAzureExecHandler is a shell into a pod via the local Azure CLI + client-go path (tier 2:
// no kubectl on the remote host). It mirrors kubeExecHandler's framing and flow control exactly
// (see kubeexec.go/term.go); only the transport differs — remotecommand instead of an SSH PTY
// session — so this stays its own stream rather than a shared abstraction.
func kubeAzureExecHandler(st *Store) application.StreamHandler {
	return func(c *application.StreamConn) {
		ctx, cancel := context.WithCancel(c.Context())
		defer cancel()
		send := func(v any) { b, _ := json.Marshal(v); c.Send(append([]byte{1}, b...)) }
		s := &session{ctx: ctx, cancel: cancel, replies: make(chan Reply, 4)}
		s.send = func(v any) { send(v) }

		var mu sync.Mutex
		cond := sync.NewCond(&mu)
		unacked := 0
		var stdinW *io.PipeWriter
		sizeCh := make(chan remotecommand.TerminalSize, 1)
		var cols, rows uint16 = 80, 24
		started := false
		defer func() { mu.Lock(); cond.Broadcast(); mu.Unlock() }()

		sendSize := func(sz remotecommand.TerminalSize) {
			select {
			case sizeCh <- sz:
			default:
				select {
				case <-sizeCh:
				default:
				}
				select {
				case sizeCh <- sz:
				default:
				}
			}
		}

		run := func(o kubeAzureExecOpen) {
			hh, _ := st.Get(o.HostID)
			rec := st.ConnStart(hh, "kubernetes-azure-exec")
			chain, err := s.dialer(st).Dial(ctx, o.HostID)
			if err != nil {
				st.ConnEnd(rec, "failed", err.Error())
				send(map[string]any{"t": "error", "msg": err.Error()})
				return
			}
			defer chain.Close()
			azPath, err := azcli.Locate("")
			if err != nil {
				st.ConnEnd(rec, "failed", err.Error())
				send(map[string]any{"t": "error", "msg": err.Error()})
				return
			}
			az, _, err := connectAzureSession(ctx, chain, filepath.Join(st.Dir, "tmp"), azPath, o.ResourceGroup, o.Cluster, o.Subscription)
			if err != nil {
				st.ConnEnd(rec, "failed", err.Error())
				send(map[string]any{"t": "error", "msg": err.Error()})
				return
			}
			defer az.close()
			defer st.ConnEnd(rec, "ok", "")

			pr, pw := io.Pipe()
			defer pr.Close()
			mu.Lock()
			stdinW = pw
			c1, r1 := cols, rows
			mu.Unlock()
			sendSize(remotecommand.TerminalSize{Width: c1, Height: r1})

			stdout := &flowWriter{mu: &mu, cond: cond, unacked: &unacked, ctx: ctx, send: func(b []byte) error { return c.Send(append([]byte{0}, b...)) }}
			send(map[string]any{"t": "ready"})
			done := make(chan struct{})
			go func() {
				defer close(done)
				err := azureExecPod(ctx, az, o.Namespace, o.Pod, o.Container, o.Shell, pr, stdout, stdout, &chanSizeQueue{ch: sizeCh})
				if err != nil && ctx.Err() == nil {
					send(map[string]any{"t": "error", "msg": "exec failed: " + err.Error()})
				}
			}()
			select {
			case <-done:
			case <-ctx.Done():
			}
			pw.Close()
			send(map[string]any{"t": "closed"})
		}

		for {
			m, err := c.Receive()
			if err != nil || len(m) == 0 {
				return
			}
			switch m[0] {
			case 0:
				mu.Lock()
				w := stdinW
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
					c1, r1 := cols, rows
					mu.Unlock()
					sendSize(remotecommand.TerminalSize{Width: c1, Height: r1})
				}
			case 10:
				var o kubeAzureExecOpen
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

type kubeAzureExecOpen struct {
	HostID        string `json:"hostId"`
	ResourceGroup string `json:"resourceGroup"`
	Cluster       string `json:"cluster"`
	Subscription  string `json:"subscription"`
	Namespace     string `json:"namespace"`
	Pod           string `json:"pod"`
	Container     string `json:"container"`
	Shell         string `json:"shell"` // "bash" or "sh"
	Cols, Rows    uint16
}

// flowWriter applies the same hiWater/loWater backpressure as term.go's read loop, but as a
// Write (remotecommand pushes bytes to us; it doesn't let us pull them in our own loop).
type flowWriter struct {
	mu      *sync.Mutex
	cond    *sync.Cond
	unacked *int
	ctx     context.Context
	send    func([]byte) error
}

func (w *flowWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	for *w.unacked > hiWater && w.ctx.Err() == nil {
		w.cond.Wait()
	}
	*w.unacked += len(b)
	w.mu.Unlock()
	if err := w.send(b); err != nil {
		return 0, err
	}
	return len(b), nil
}

type chanSizeQueue struct {
	ch <-chan remotecommand.TerminalSize
}

func (q *chanSizeQueue) Next() *remotecommand.TerminalSize {
	v, ok := <-q.ch
	if !ok {
		return nil
	}
	return &v
}
