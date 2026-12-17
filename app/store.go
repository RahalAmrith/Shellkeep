package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	mu    sync.RWMutex
	db    *sql.DB
	vault *Vault
	Dir   string
}

// DB returns the current database handle. While the vault is locked this is a handle on which every
// operation fails with VAULT_LOCKED, so callers never see a nil pointer.
func (s *Store) DB() *sql.DB { s.mu.RLock(); defer s.mu.RUnlock(); return s.db }

func (s *Store) setDB(db *sql.DB) {
	s.mu.Lock()
	old := s.db
	s.db = db
	s.mu.Unlock()
	if old != nil && old != db {
		old.Close()
	}
}

// HostDTO is what the frontend sees: never contains secrets.
type HostDTO struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Addr       string   `json:"addr"`
	Port       int      `json:"port"`
	User       string   `json:"user"`
	Auth       string   `json:"auth"` // password | key | agent | entra
	KeyPath    string   `json:"keyPath"`
	KeyMode    string   `json:"keyMode"` // path | paste — only meaningful when Auth=="key"
	Color      string   `json:"color"`
	OS         string   `json:"os"`
	Icon       string   `json:"icon"` // server | database | web | cache | jump | cloud | container | desktop | network | storage
	Tags       []string `json:"tags"`
	Jump       []string `json:"jump"` // host ids, in order (used when JumpMode=custom)
	GroupID    string   `json:"groupId"`
	JumpMode   string   `json:"jumpMode"` // custom | direct | inherit
	HasSecret  bool     `json:"hasSecret"`
	HasKeyData bool     `json:"hasKeyData"`
	LastUsed   int64    `json:"lastUsed"`
}

// HostInput: Secret and KeyData are write-only (empty = keep existing, "\x00clear" = remove).
type HostInput struct {
	HostDTO
	Secret  string `json:"secret"`
	KeyData string `json:"keyData"`
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	ms := uint64(time.Now().UnixMilli())
	for i := 0; i < 6; i++ {
		b[i] = byte(ms >> (8 * (5 - i)))
	}
	return hex.EncodeToString(b)
}

// openStore returns an UNLOCKED, in-memory store with a random key and no file backing. Used by tests;
// the application itself goes through Engine (encrypted vault file).
func openStore() (*Store, error) {
	dir := os.Getenv("SHELLKEEP_DATA_DIR")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(base, "Shellkeep")
	}
	os.MkdirAll(dir, 0o700)
	st := newStore(dir)
	db, err := openMemDB()
	if err != nil {
		return nil, err
	}
	st.setDB(db)
	k := make([]byte, 32)
	rand.Read(k)
	st.vault.SetKey(k)
	return st, nil
}

func (s *Store) scan(r interface{ Scan(...any) error }) (HostDTO, error) {
	var h HostDTO
	var tags, jump string
	var sec, kd []byte
	err := r.Scan(&h.ID, &h.Label, &h.Addr, &h.Port, &h.User, &h.Auth, &h.KeyPath, &h.KeyMode, &h.Color, &h.OS, &h.Icon, &tags, &jump, &sec, &kd, &h.LastUsed, &h.GroupID, &h.JumpMode)
	json.Unmarshal([]byte(tags), &h.Tags)
	json.Unmarshal([]byte(jump), &h.Jump)
	if h.Tags == nil {
		h.Tags = []string{}
	}
	if h.Jump == nil {
		h.Jump = []string{}
	}
	h.HasSecret = len(sec) > 0
	h.HasKeyData = len(kd) > 0
	if h.JumpMode == "" {
		h.JumpMode = "custom"
	}
	if h.KeyMode == "" {
		h.KeyMode = "path"
	}
	if !validHostIcons[h.Icon] {
		h.Icon = "server"
	}
	return h, err
}

// validHostIcons are the icon keys the frontend offers a picker for; anything else (empty, or from an
// older/foreign vault snapshot) falls back to "server".
var validHostIcons = map[string]bool{
	"server": true, "database": true, "web": true, "cache": true, "jump": true,
	"cloud": true, "container": true, "desktop": true, "network": true, "storage": true,
}

const cols = `id,label,addr,port,user,auth,key_path,key_mode,color,os,icon,tags,jump,secret,key_data,last_used,group_id,jump_mode`

func (s *Store) List() ([]HostDTO, error) {
	rows, err := s.DB().Query(`SELECT ` + cols + ` FROM hosts ORDER BY label COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HostDTO{}
	for rows.Next() {
		h, err := s.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) Get(id string) (HostDTO, error) {
	return s.scan(s.DB().QueryRow(`SELECT `+cols+` FROM hosts WHERE id=?`, id))
}

func (s *Store) Secret(id string) (string, error) {
	var blob []byte
	if err := s.DB().QueryRow(`SELECT secret FROM hosts WHERE id=?`, id).Scan(&blob); err != nil || len(blob) == 0 {
		return "", err
	}
	b, err := s.vault.Open(blob)
	return string(b), err
}

// KeyData returns the pasted private-key PEM for hosts using KeyMode=="paste" (empty if none saved).
func (s *Store) KeyData(id string) (string, error) {
	var blob []byte
	if err := s.DB().QueryRow(`SELECT key_data FROM hosts WHERE id=?`, id).Scan(&blob); err != nil || len(blob) == 0 {
		return "", err
	}
	b, err := s.vault.Open(blob)
	return string(b), err
}

// chainOf validates the jump chain (exists, no cycles, depth ≤ 8).
func (s *Store) validateJump(id string, jump []string) error {
	if len(jump) > 8 {
		return errors.New("jump chain too long (max 8 hops)")
	}
	all, err := s.List()
	if err != nil {
		return err
	}
	m := map[string]HostDTO{}
	for _, h := range all {
		m[h.ID] = h
	}
	groups := s.groupMap()
	eff := func(h HostDTO) []string { return effectiveJump(h, groups) }
	var visit func(cur string, depth int) error
	visit = func(cur string, depth int) error {
		if cur == id {
			return errors.New("jump chain would loop back to this host")
		}
		if depth > 16 {
			return errors.New("jump chain too deep")
		}
		h, ok := m[cur]
		if !ok {
			return fmt.Errorf("jump host %q no longer exists", cur)
		}
		for _, j := range eff(h) {
			if err := visit(j, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	for _, j := range jump {
		if err := visit(j, 0); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Save(in HostInput) (HostDTO, error) {
	h := in.HostDTO
	h.Label, h.Addr, h.User = strings.TrimSpace(h.Label), strings.TrimSpace(h.Addr), strings.TrimSpace(h.User)
	if h.Label == "" || h.Addr == "" {
		return h, errors.New("label and address are required")
	}
	if h.Port == 0 {
		h.Port = 22
	}
	if h.Port < 1 || h.Port > 65535 {
		return h, errors.New("port must be between 1 and 65535")
	}
	switch h.Auth {
	case "password", "key", "agent", "entra":
	default:
		h.Auth = "password"
	}
	switch h.KeyMode {
	case "path", "paste":
	default:
		h.KeyMode = "path"
	}
	if h.Auth != "entra" && h.User == "" {
		return h, errors.New("username is required")
	}
	if h.Tags == nil {
		h.Tags = []string{}
	}
	if h.Jump == nil {
		h.Jump = []string{}
	}
	if h.Color == "" {
		h.Color = "#5b8cff"
	}
	if !validHostIcons[h.Icon] {
		h.Icon = "server"
	}
	switch h.JumpMode {
	case "custom", "direct", "inherit":
	default:
		h.JumpMode = "custom"
	}
	isNew := h.ID == ""
	if isNew {
		h.ID = newID()
	}
	if err := s.validateJump(h.ID, h.Jump); err != nil {
		return h, err
	}
	tags, _ := json.Marshal(h.Tags)
	jump, _ := json.Marshal(h.Jump)
	if isNew {
		_, err := s.DB().Exec(`INSERT INTO hosts(id,label,addr,port,user,auth,key_path,key_mode,color,os,icon,tags,jump,created,group_id,jump_mode) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			h.ID, h.Label, h.Addr, h.Port, h.User, h.Auth, h.KeyPath, h.KeyMode, h.Color, h.OS, h.Icon, string(tags), string(jump), time.Now().UnixMilli(), h.GroupID, h.JumpMode)
		if err != nil {
			return h, err
		}
	} else {
		_, err := s.DB().Exec(`UPDATE hosts SET label=?,addr=?,port=?,user=?,auth=?,key_path=?,key_mode=?,color=?,os=?,icon=?,tags=?,jump=?,group_id=?,jump_mode=? WHERE id=?`,
			h.Label, h.Addr, h.Port, h.User, h.Auth, h.KeyPath, h.KeyMode, h.Color, h.OS, h.Icon, string(tags), string(jump), h.GroupID, h.JumpMode, h.ID)
		if err != nil {
			return h, err
		}
	}
	switch in.Secret {
	case "":
	case "\x00clear":
		s.DB().Exec(`UPDATE hosts SET secret=NULL WHERE id=?`, h.ID)
	default:
		s.DB().Exec(`UPDATE hosts SET secret=? WHERE id=?`, s.vault.Seal([]byte(in.Secret)), h.ID)
	}
	switch in.KeyData {
	case "":
	case "\x00clear":
		s.DB().Exec(`UPDATE hosts SET key_data=NULL WHERE id=?`, h.ID)
	default:
		s.DB().Exec(`UPDATE hosts SET key_data=? WHERE id=?`, s.vault.Seal([]byte(in.KeyData)), h.ID)
	}
	// Path mode also snapshots the key file's own content into key_data (silently, best-effort):
	// the vault file itself must be portable to another machine, and a bare path wouldn't be.
	if h.Auth == "key" && h.KeyMode == "path" && h.KeyPath != "" {
		if pem, err := readPrivateKeyFile(h.KeyPath); err == nil {
			s.DB().Exec(`UPDATE hosts SET key_data=? WHERE id=?`, s.vault.Seal(pem), h.ID)
		}
	}
	return s.Get(h.ID)
}

// Delete refuses while other hosts use this host as a jump hop.
func (s *Store) Delete(id string) error {
	all, err := s.List()
	if err != nil {
		return err
	}
	var users []string
	groups := s.groupMap()
	for _, g := range groups {
		for _, j := range g.Jump {
			if j == id {
				users = append(users, "group “"+g.Name+"”")
			}
		}
	}
	for _, h := range all {
		if h.JumpMode != "custom" {
			continue
		}
		for _, j := range h.Jump {
			if j == id {
				users = append(users, h.Label)
			}
		}
	}
	if len(users) > 0 {
		return fmt.Errorf("used as a jump host by: %s", strings.Join(users, ", "))
	}
	_, err = s.DB().Exec(`DELETE FROM hosts WHERE id=?`, id)
	return err
}

func (s *Store) Touch(id string) {
	s.DB().Exec(`UPDATE hosts SET last_used=? WHERE id=?`, time.Now().UnixMilli(), id)
}

func (s *Store) Duplicate(id string) (HostDTO, error) {
	src, err := s.Get(id)
	if err != nil {
		return HostDTO{}, errors.New("host not found")
	}
	var blob, kblob []byte
	s.DB().QueryRow(`SELECT secret FROM hosts WHERE id=?`, id).Scan(&blob)
	s.DB().QueryRow(`SELECT key_data FROM hosts WHERE id=?`, id).Scan(&kblob)
	src.ID, src.Label = "", src.Label+" (copy)"
	h, err := s.Save(HostInput{HostDTO: src})
	if err != nil {
		return h, err
	}
	if len(blob) > 0 {
		s.DB().Exec(`UPDATE hosts SET secret=? WHERE id=?`, blob, h.ID)
		h.HasSecret = true
	}
	if len(kblob) > 0 {
		s.DB().Exec(`UPDATE hosts SET key_data=? WHERE id=?`, kblob, h.ID)
		h.HasKeyData = true
	}
	return h, nil
}

// RecordKnown stores a trusted host key (used by tests and import helpers).
func (s *Store) RecordKnown(hostport, keytype, fp string, key []byte) {
	s.DB().Exec(`INSERT OR REPLACE INTO known_hosts(hostport,keytype,fp,key,first_seen) VALUES(?,?,?,?,?)`, hostport, keytype, fp, key, time.Now().UnixMilli())
}
