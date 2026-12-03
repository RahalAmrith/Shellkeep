package main

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"
)

type ConnRecord struct {
	ID        int64  `json:"id"`
	HostID    string `json:"hostId"`
	HostLabel string `json:"hostLabel"`
	Kind      string `json:"kind"` // terminal | sftp
	Started   int64  `json:"started"`
	Ended     int64  `json:"ended"`
	Status    string `json:"status"` // ok | failed
	Detail    string `json:"detail"`
}

type CmdRecord struct {
	ID       int64  `json:"id"`
	HostID   string `json:"hostId"`
	Cmd      string `json:"cmd"`
	Count    int    `json:"count"`
	LastUsed int64  `json:"lastUsed"`
}

func (s *Store) Setting(k, def string) string {
	var v string
	if s.DB().QueryRow(`SELECT v FROM settings WHERE k=?`, k).Scan(&v) != nil {
		return def
	}
	return v
}
func (s *Store) SetSetting(k, v string) {
	s.DB().Exec(`INSERT OR REPLACE INTO settings(k,v) VALUES(?,?)`, k, v)
}

func (s *Store) ConnStart(h HostDTO, kind string) int64 {
	r, err := s.DB().Exec(`INSERT INTO conn_history(host_id,host_label,kind,started) VALUES(?,?,?,?)`, h.ID, h.Label, kind, time.Now().UnixMilli())
	if err != nil {
		return 0
	}
	id, _ := r.LastInsertId()
	return id
}
func (s *Store) ConnEnd(id int64, status, detail string) {
	if id == 0 {
		return
	}
	if len(detail) > 400 {
		detail = detail[:400]
	}
	s.DB().Exec(`UPDATE conn_history SET ended=?, status=?, detail=? WHERE id=?`, time.Now().UnixMilli(), status, detail, id)
}

type HistoryService struct {
	St    *Store
	mu    sync.Mutex
	cache []CmdRecord // decrypted, loaded lazily
	ready bool
}

func (h *HistoryService) load() {
	h.cache = h.cache[:0]
	rows, err := h.St.DB().Query(`SELECT id,host_id,cmd,count,last_used FROM cmd_history ORDER BY last_used DESC LIMIT 5000`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var r CmdRecord
		var blob []byte
		rows.Scan(&r.ID, &r.HostID, &blob, &r.Count, &r.LastUsed)
		if b, err := h.St.vault.Open(blob); err == nil {
			r.Cmd = string(b)
			h.cache = append(h.cache, r)
		}
	}
	h.ready = true
}

func (h *HistoryService) Connections(limit int) ([]ConnRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := h.St.DB().Query(`SELECT id,host_id,host_label,kind,started,ended,status,detail FROM conn_history ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConnRecord{}
	for rows.Next() {
		var r ConnRecord
		rows.Scan(&r.ID, &r.HostID, &r.HostLabel, &r.Kind, &r.Started, &r.Ended, &r.Status, &r.Detail)
		out = append(out, r)
	}
	return out, nil
}

func (h *HistoryService) ClearConnections() error {
	_, err := h.St.DB().Exec(`DELETE FROM conn_history`)
	return err
}

func (h *HistoryService) Enabled() bool { return h.St.Setting("history.commands", "on") == "on" }
func (h *HistoryService) SetEnabled(on bool) {
	v := "off"
	if on {
		v = "on"
	}
	h.St.SetSetting("history.commands", v)
}

// RecordCommand stores a typed command (encrypted at rest). Frontend filters
// password prompts / alt-screen apps; we additionally drop obviously secret-looking lines.
func (h *HistoryService) RecordCommand(hostID, cmd string) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" || len(cmd) > 2000 || !h.Enabled() || looksSecret(cmd) {
		return
	}
	sum := sha256.Sum256([]byte(cmd))
	hash := hex.EncodeToString(sum[:8])
	now := time.Now().UnixMilli()
	res, err := h.St.DB().Exec(`UPDATE cmd_history SET count=count+1,last_used=? WHERE host_id=? AND hash=?`, now, hostID, hash)
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		h.St.DB().Exec(`INSERT INTO cmd_history(host_id,hash,cmd,last_used) VALUES(?,?,?,?)`, hostID, hash, h.St.vault.Seal([]byte(cmd)), now)
	}
	h.mu.Lock()
	h.ready = false
	h.mu.Unlock()
}

func looksSecret(c string) bool {
	l := strings.ToLower(c)
	for _, k := range []string{"password=", "passwd=", "token=", "secret=", "api_key=", "apikey=", "authorization:", "-p'", `--password`, "bearer "} {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}

// Suggest returns up to limit commands starting with prefix: this host first, then others; by frequency/recency.
func (h *HistoryService) Suggest(hostID, prefix string, limit int) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.ready {
		h.load()
	}
	if limit <= 0 || limit > 10 {
		limit = 5
	}
	type sc struct {
		c string
		s float64
	}
	var res []sc
	seen := map[string]bool{}
	now := float64(time.Now().UnixMilli())
	for _, r := range h.cache {
		if len(r.Cmd) <= len(prefix) || !strings.HasPrefix(r.Cmd, prefix) || seen[r.Cmd] {
			continue
		}
		seen[r.Cmd] = true
		age := (now - float64(r.LastUsed)) / 3.6e6 // hours
		score := float64(r.Count)*2 - age/24
		if r.HostID == hostID {
			score += 100
		}
		res = append(res, sc{r.Cmd, score})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].s > res[j].s })
	out := []string{}
	for i := 0; i < len(res) && i < limit; i++ {
		out = append(out, res[i].c)
	}
	return out
}

func (h *HistoryService) Commands(query string, limit int) []CmdRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.ready {
		h.load()
	}
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	q := strings.ToLower(query)
	out := []CmdRecord{}
	for _, r := range h.cache {
		if q == "" || strings.Contains(strings.ToLower(r.Cmd), q) {
			out = append(out, r)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func (h *HistoryService) DeleteCommand(id int64) error {
	_, err := h.St.DB().Exec(`DELETE FROM cmd_history WHERE id=?`, id)
	h.mu.Lock()
	h.ready = false
	h.mu.Unlock()
	return err
}

func (h *HistoryService) ClearCommands() error {
	_, err := h.St.DB().Exec(`DELETE FROM cmd_history`)
	h.mu.Lock()
	h.ready = false
	h.mu.Unlock()
	return err
}
