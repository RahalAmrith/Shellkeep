package main

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Engine owns the encrypted vault file. While unlocked, the working copy lives in an in-memory SQLite
// database; every change is re-encrypted to disk (debounced); locking wipes the in-memory copy and the keys.
type Engine struct {
	St      *Store
	dir     string
	cfgPath string

	mu       sync.Mutex
	unlocked bool
	path     string
	key      []byte
	salt     []byte
	kdf      kdfParams
	vkey     []byte
	last     int64
	saveErr  error
	stop     chan struct{}
	fails    int
}

type Config struct {
	LastVault   string `json:"lastVault"`
	AutoLockMin int    `json:"autoLockMin"`
}

func NewEngine(dir string) *Engine {
	os.MkdirAll(dir, 0o700)
	return &Engine{St: newStore(dir), dir: dir, cfgPath: filepath.Join(dir, "config.json")}
}

func (e *Engine) Config() Config {
	c := Config{AutoLockMin: 15}
	if b, err := os.ReadFile(e.cfgPath); err == nil {
		json.Unmarshal(b, &c)
	}
	return c
}

func (e *Engine) SaveConfig(c Config) {
	b, _ := json.MarshalIndent(c, "", "  ")
	os.WriteFile(e.cfgPath, b, 0o600)
}

func (e *Engine) DefaultVaultPath() string { return filepath.Join(e.dir, "vault.shellkeep") }

func (e *Engine) Unlocked() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.unlocked }
func (e *Engine) Path() string   { e.mu.Lock(); defer e.mu.Unlock(); return e.path }

func (e *Engine) throttle() {
	if e.fails > 0 {
		d := time.Duration(e.fails) * time.Second
		if d > 5*time.Second {
			d = 5 * time.Second
		}
		time.Sleep(d)
	}
}

func (e *Engine) uniqueVaultPath() string {
	p := e.DefaultVaultPath()
	for i := 2; i < 1000; i++ {
		if _, err := os.Stat(p); err != nil {
			return p
		}
		p = filepath.Join(e.dir, fmt.Sprintf("vault-%d.shellkeep", i))
	}
	return p
}

func checkPassword(pw string) error {
	if len(pw) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	return nil
}

func (e *Engine) activate(db *sql.DB, vkey, key, salt []byte, kdf kdfParams, path string) {
	e.St.setDB(db)
	e.St.vault.SetKey(vkey)
	e.vkey, e.key, e.salt, e.kdf, e.path = vkey, key, salt, kdf, path
	e.unlocked = true
	e.last = -1
	e.stop = make(chan struct{})
	go e.persistLoop(e.stop)
	c := e.Config()
	c.LastVault = path
	e.SaveConfig(c)
}

func (e *Engine) Unlock(path, password string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.unlocked {
		return errors.New("the vault is already unlocked")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("cannot read vault file: %w", err)
	}
	e.throttle()
	o, err := openContainer(data, password)
	if err != nil {
		if errors.Is(err, errBadPassword) {
			e.fails++
		}
		return err
	}
	e.fails = 0
	snap, err := parseSnapshot(o.plain)
	if err != nil {
		return err
	}
	if snap.Kind != "vault" {
		return errors.New("this file is an export bundle, not a vault — use Import inside the app")
	}
	vkey, err := base64.StdEncoding.DecodeString(snap.VKey)
	if err != nil || len(vkey) != 32 {
		return errors.New("vault file is missing its internal key")
	}
	db, err := openMemDB()
	if err != nil {
		return err
	}
	for _, t := range vaultTables {
		if td, ok := snap.Tables[t]; ok {
			if _, err := insertRows(db, t, td, "", nil); err != nil {
				db.Close()
				return fmt.Errorf("loading %s: %w", t, err)
			}
		}
	}
	e.activate(db, vkey, o.key, o.salt, o.kdf, path)
	return nil
}

func (e *Engine) Create(path, password string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.unlocked {
		return errors.New("the vault is already unlocked")
	}
	if err := checkPassword(password); err != nil {
		return err
	}
	if path == "" { // new vaults are stored in the app's own folder; never ask the user for a location
		path = e.uniqueVaultPath()
	}
	if _, err := os.Stat(path); err == nil {
		return errors.New("a file already exists at that path — choose a new name or open it instead")
	}
	vkey := make([]byte, 32)
	salt := make([]byte, 16)
	rand.Read(vkey)
	rand.Read(salt)
	kdf := defaultKDF()
	key := deriveKey(password, salt, kdf)
	db, err := openMemDB()
	if err != nil {
		return err
	}
	e.St.setDB(db)
	e.St.vault.SetKey(vkey)
	e.St.seedSnippets()
	e.activate(e.St.DB(), vkey, key, salt, kdf, path)
	if err := e.saveLocked(); err != nil {
		return err
	}
	return nil
}

func (e *Engine) buildSnapshot() ([]byte, error) {
	snap := Snapshot{Version: 1, Kind: "vault", VKey: base64.StdEncoding.EncodeToString(e.vkey), Created: time.Now().Unix(), Tables: map[string]tableData{}}
	db := e.St.DB()
	for _, t := range vaultTables {
		td, err := dumpTable(db, t)
		if err != nil {
			return nil, err
		}
		snap.Tables[t] = td
	}
	return json.Marshal(snap)
}

func (e *Engine) saveLocked() error {
	if !e.unlocked {
		return nil
	}
	plain, err := e.buildSnapshot()
	if err != nil {
		e.saveErr = err
		return err
	}
	blob, err := sealContainer(plain, e.key, e.salt, e.kdf)
	if err != nil {
		e.saveErr = err
		return err
	}
	if err := writeAtomic(e.path, blob); err != nil {
		e.saveErr = err
		return err
	}
	e.saveErr = nil
	return nil
}

func (e *Engine) persistLoop(stop chan struct{}) {
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			e.mu.Lock()
			if e.unlocked {
				var c int64
				if e.St.DB().QueryRow(`SELECT total_changes()`).Scan(&c) == nil && c != e.last {
					if e.saveLocked() == nil {
						e.last = c
					}
				}
			}
			e.mu.Unlock()
		}
	}
}

// Save forces an immediate write (used on quit and before lock).
func (e *Engine) Save() error { e.mu.Lock(); defer e.mu.Unlock(); return e.saveLocked() }

func (e *Engine) SaveError() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.saveErr != nil {
		return e.saveErr.Error()
	}
	return ""
}

func (e *Engine) Lock() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.unlocked {
		return nil
	}
	err := e.saveLocked()
	close(e.stop)
	for i := range e.key {
		e.key[i] = 0
	}
	for i := range e.vkey {
		e.vkey[i] = 0
	}
	e.key, e.vkey = nil, nil
	e.St.setDB(newLockedDB()) // drops the in-memory database
	e.St.vault.Clear()
	e.unlocked = false
	return err
}

func (e *Engine) ChangePassword(oldPw, newPw string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.unlocked {
		return errNoKey
	}
	if err := checkPassword(newPw); err != nil {
		return err
	}
	e.throttle()
	if subtle.ConstantTimeCompare(deriveKey(oldPw, e.salt, e.kdf), e.key) != 1 {
		e.fails++
		return errors.New("current password is incorrect")
	}
	e.fails = 0
	salt := make([]byte, 16)
	rand.Read(salt)
	e.salt = salt
	e.key = deriveKey(newPw, salt, e.kdf)
	return e.saveLocked()
}
