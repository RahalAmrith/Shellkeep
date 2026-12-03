package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/pkg/sftp"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type FileEntry struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime int64  `json:"modTime"`
	IsDir   bool   `json:"isDir"`
	IsLink  bool   `json:"isLink"`
}

type sftpMsg struct {
	T      string `json:"t"` // open | reply | req
	ID     int    `json:"id"`
	HostID string `json:"hostId"`
	Op     string `json:"op"`
	Path   string `json:"path"`
	To     string `json:"to"`
	Reply  Reply  `json:"reply"`
}

func sortEntries(es []FileEntry) {
	sort.Slice(es, func(i, j int) bool {
		if es[i].IsDir != es[j].IsDir {
			return es[i].IsDir
		}
		return strings.ToLower(es[i].Name) < strings.ToLower(es[j].Name)
	})
}

// safeLocalName: server-controlled names must never escape the target directory (INV-8).
func safeLocalName(n string) (string, error) {
	if n == "" || n == "." || n == ".." || strings.ContainsAny(n, "/\\\x00") {
		return "", fmt.Errorf("refusing unsafe file name %q", n)
	}
	return n, nil
}

func sftpHandler(st *Store) application.StreamHandler {
	return func(c *application.StreamConn) {
		ctx, cancel := context.WithCancel(c.Context())
		defer cancel()
		var wmu sync.Mutex
		s := &session{ctx: ctx, cancel: cancel, replies: make(chan Reply, 4)}
		s.send = func(v any) { wmu.Lock(); c.SendJSON(v); wmu.Unlock() }
		var cl *sftp.Client
		var chain *Chain
		defer func() {
			if cl != nil {
				cl.Close()
			}
			if chain != nil {
				chain.Close()
			}
		}()
		ready := make(chan struct{})
		respond := func(id int, data any, err error) {
			if err != nil {
				s.send(map[string]any{"t": "res", "id": id, "ok": false, "err": err.Error()})
				return
			}
			s.send(map[string]any{"t": "res", "id": id, "ok": true, "data": data})
		}
		for {
			var m sftpMsg
			if err := c.ReceiveJSON(&m); err != nil {
				return
			}
			switch m.T {
			case "open":
				go func() {
					hh, _ := st.Get(m.HostID)
					rec := st.ConnStart(hh, "sftp")
					ch, err := s.dialer(st).Dial(ctx, m.HostID)
					if err != nil {
						st.ConnEnd(rec, "failed", err.Error())
					} else {
						go func() { <-ctx.Done(); st.ConnEnd(rec, "ok", "") }()
					}
					if err == nil {
						var cc *sftp.Client
						cc, err = sftp.NewClient(ch.Leaf, sftp.MaxConcurrentRequestsPerFile(64))
						if err != nil {
							ch.Close()
							err = fmt.Errorf("SFTP subsystem unavailable: %v", err)
						} else {
							chain, cl = ch, cc
						}
					}
					if err != nil {
						s.send(map[string]any{"t": "error", "msg": err.Error()})
						return
					}
					home, _ := cl.RealPath(".")
					s.send(map[string]any{"t": "ready", "home": home})
					close(ready)
				}()
			case "reply":
				select {
				case s.replies <- m.Reply:
				default:
				}
			case "req":
				select {
				case <-ready:
				default:
					respond(m.ID, nil, errors.New("not connected yet"))
					continue
				}
				go func(m sftpMsg) {
					switch m.Op {
					case "list":
						fis, err := cl.ReadDir(m.Path)
						if err != nil {
							respond(m.ID, nil, err)
							return
						}
						out := make([]FileEntry, 0, len(fis))
						for _, fi := range fis {
							out = append(out, FileEntry{Name: fi.Name(), Size: fi.Size(), Mode: fi.Mode().String(), ModTime: fi.ModTime().Unix(), IsDir: fi.IsDir(), IsLink: fi.Mode()&os.ModeSymlink != 0})
						}
						sortEntries(out)
						rp, _ := cl.RealPath(m.Path)
						respond(m.ID, map[string]any{"path": rp, "entries": out}, nil)
					case "mkdir":
						respond(m.ID, nil, cl.MkdirAll(m.Path))
					case "rename":
						respond(m.ID, nil, cl.Rename(m.Path, m.To))
					case "remove":
						fi, err := cl.Lstat(m.Path)
						if err != nil {
							respond(m.ID, nil, err)
							return
						}
						if fi.IsDir() {
							respond(m.ID, nil, cl.RemoveAll(m.Path))
						} else {
							respond(m.ID, nil, cl.Remove(m.Path))
						}
					case "get": // Path=remote file or dir, To=local directory
						prog := func(b, t int64, n string) {
							s.send(map[string]any{"t": "progress", "id": m.ID, "bytes": b, "total": t, "name": n})
						}
						n, err := downloadTree(ctx, cl, m.Path, m.To, prog)
						respond(m.ID, map[string]any{"bytes": n}, err)
					case "put": // Path=local file or dir, To=remote directory
						prog := func(b, t int64, n string) {
							s.send(map[string]any{"t": "progress", "id": m.ID, "bytes": b, "total": t, "name": n})
						}
						n, err := uploadTree(ctx, cl, m.Path, m.To, prog)
						respond(m.ID, map[string]any{"bytes": n}, err)
					default:
						respond(m.ID, nil, errors.New("unknown op"))
					}
				}(m)
			}
		}
	}
}

type progressW struct {
	w     io.Writer
	n     int64
	total int64
	last  int64
	cb    func(b, t int64)
}

func (p *progressW) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.n += int64(n)
	if p.n-p.last > 512<<10 || p.n == p.total {
		p.last = p.n
		p.cb(p.n, p.total)
	}
	return n, err
}

type progressR struct {
	r     io.Reader
	n     int64
	total int64
	last  int64
	cb    func(b, t int64)
}

func (p *progressR) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.n += int64(n)
	if p.n-p.last > 512<<10 || err == io.EOF {
		p.last = p.n
		p.cb(p.n, p.total)
	}
	return n, err
}

var _ = json.Marshal

type progFn func(bytes, total int64, name string)

// uploadTree uploads a file or directory (recursively, symlinks skipped).
func uploadTree(ctx context.Context, cl *sftp.Client, local, remoteDir string, prog progFn) (int64, error) {
	fi, err := os.Lstat(local)
	if err != nil {
		return 0, err
	}
	var total int64
	filepath.WalkDir(local, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, e := d.Info(); e == nil {
				total += i.Size()
			}
		}
		return nil
	})
	var done int64
	base := uniqueRemote(cl, remoteDir, filepath.Base(local))
	if !fi.IsDir() {
		if !fi.Mode().IsRegular() {
			return 0, fmt.Errorf("%s is not a regular file", base)
		}
		return copyUp(ctx, cl, local, path.Join(remoteDir, base), &done, total, prog)
	}
	root := path.Join(remoteDir, base)
	err = filepath.WalkDir(local, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, _ := filepath.Rel(local, p)
		dst := path.Join(root, filepath.ToSlash(rel))
		switch {
		case d.IsDir():
			return cl.MkdirAll(dst)
		case d.Type().IsRegular():
			_, e := copyUp(ctx, cl, p, dst, &done, total, prog)
			return e
		}
		return nil // skip symlinks/devices
	})
	return done, err
}

func copyUp(ctx context.Context, cl *sftp.Client, src, dst string, done *int64, total int64, prog progFn) (int64, error) {
	f, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	part := dst + ".part"
	w, err := cl.Create(part)
	if err != nil {
		return 0, err
	}
	base := *done
	n, err := w.ReadFrom(&progressR{r: &ctxReader{ctx, f}, total: total, cb: func(b, _ int64) { *done = base + b; prog(*done, total, path.Base(dst)) }})
	w.Close()
	if err != nil {
		cl.Remove(part)
		return n, err
	}
	*done = base + n
	cl.Remove(dst)
	return n, cl.Rename(part, dst)
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(b)
}

// downloadTree downloads a remote file or directory into localDir. Every
// server-supplied name is validated (INV-8).
func downloadTree(ctx context.Context, cl *sftp.Client, remote, localDir string, prog progFn) (int64, error) {
	fi, err := cl.Stat(remote)
	if err != nil {
		return 0, err
	}
	name, err := safeLocalName(path.Base(remote))
	if err != nil {
		return 0, err
	}
	var total int64
	if fi.IsDir() {
		w := cl.Walk(remote)
		for w.Step() {
			if w.Err() == nil && w.Stat().Mode().IsRegular() {
				total += w.Stat().Size()
			}
		}
	} else {
		total = fi.Size()
	}
	var done int64
	name = uniqueLocal(localDir, name)
	if !fi.IsDir() {
		return copyDown(ctx, cl, remote, filepath.Join(localDir, name), &done, total, prog)
	}
	rootLocal := filepath.Join(localDir, name)
	w := cl.Walk(remote)
	for w.Step() {
		if err := w.Err(); err != nil {
			return done, err
		}
		if ctx.Err() != nil {
			return done, ctx.Err()
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(w.Path(), remote), "/")
		dst := rootLocal
		if rel != "" {
			for _, el := range strings.Split(rel, "/") {
				if _, err := safeLocalName(el); err != nil {
					return done, err
				}
			}
			dst = filepath.Join(rootLocal, filepath.FromSlash(rel))
		}
		if c := filepath.Clean(dst); c != rootLocal && !strings.HasPrefix(c, rootLocal+string(filepath.Separator)) {
			return done, fmt.Errorf("refusing path outside target: %q", rel)
		}
		st := w.Stat()
		switch {
		case st.IsDir():
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return done, err
			}
		case st.Mode().IsRegular():
			if _, err := copyDown(ctx, cl, w.Path(), dst, &done, total, prog); err != nil {
				return done, err
			}
		}
	}
	return done, nil
}

func copyDown(ctx context.Context, cl *sftp.Client, remote, dst string, done *int64, total int64, prog progFn) (int64, error) {
	r, err := cl.Open(remote)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return 0, err
	}
	base := *done
	n, err := r.WriteTo(&progressW{w: &ctxWriter{ctx, f}, total: total, cb: func(b, _ int64) { *done = base + b; prog(*done, total, filepath.Base(dst)) }})
	f.Close()
	if err != nil {
		os.Remove(part)
		return n, err
	}
	*done = base + n
	return n, os.Rename(part, dst)
}

type ctxWriter struct {
	ctx context.Context
	w   io.Writer
}

func (c *ctxWriter) Write(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.w.Write(b)
}

// Conflict policy (default): never overwrite — pick "name (2).ext".
func numbered(name string, i int) string {
	ext := path.Ext(name)
	if name == ext { // dotfile
		ext = ""
	}
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
}

func uniqueRemote(cl *sftp.Client, dir, name string) string {
	cand := name
	for i := 2; i < 1000; i++ {
		if _, err := cl.Lstat(path.Join(dir, cand)); err != nil {
			return cand
		}
		cand = numbered(name, i)
	}
	return cand
}

func uniqueLocal(dir, name string) string {
	cand := name
	for i := 2; i < 1000; i++ {
		if _, err := os.Lstat(filepath.Join(dir, cand)); err != nil {
			return cand
		}
		cand = numbered(name, i)
	}
	return cand
}
