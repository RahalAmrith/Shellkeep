package main

import (
	"database/sql"
	"database/sql/driver"
	"errors"

	_ "modernc.org/sqlite"
)

// ---- locked database: every operation fails cleanly ----
type lockedDriver struct{}

func (lockedDriver) Open(string) (driver.Conn, error) { return nil, errNoKey }

func init() { sql.Register("shellkeep-locked", lockedDriver{}) }

func newLockedDB() *sql.DB { db, _ := sql.Open("shellkeep-locked", ""); return db }

func newStore(dir string) *Store { return &Store{db: newLockedDB(), vault: &Vault{}, Dir: dir} }

// openMemDB opens a private in-memory SQLite database (single connection) with the full schema.
func openMemDB() (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)
	if err := initSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Tables persisted in the vault file (order matters only for readability).
var vaultTables = []string{"hosts", "groups", "snippets", "forwards", "known_hosts", "conn_history", "cmd_history", "settings"}

func initSchema(db *sql.DB) error {
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS hosts(
 id TEXT PRIMARY KEY, label TEXT NOT NULL, addr TEXT NOT NULL, port INTEGER NOT NULL DEFAULT 22,
 user TEXT NOT NULL DEFAULT '', auth TEXT NOT NULL DEFAULT 'password', key_path TEXT NOT NULL DEFAULT '',
 key_mode TEXT NOT NULL DEFAULT 'path', key_data BLOB,
 color TEXT NOT NULL DEFAULT '#5b8cff', os TEXT NOT NULL DEFAULT 'linux', icon TEXT NOT NULL DEFAULT 'server', tags TEXT NOT NULL DEFAULT '[]',
 jump TEXT NOT NULL DEFAULT '[]', secret BLOB, created INTEGER NOT NULL, last_used INTEGER NOT NULL DEFAULT 0,
 group_id TEXT NOT NULL DEFAULT '', jump_mode TEXT NOT NULL DEFAULT 'custom');
CREATE TABLE IF NOT EXISTS known_hosts(
 hostport TEXT NOT NULL, keytype TEXT NOT NULL, fp TEXT NOT NULL, key BLOB NOT NULL, first_seen INTEGER NOT NULL,
 PRIMARY KEY(hostport, keytype));
CREATE TABLE IF NOT EXISTS groups(id TEXT PRIMARY KEY, name TEXT NOT NULL, color TEXT NOT NULL DEFAULT '#5b8cff', jump TEXT NOT NULL DEFAULT '[]', created INTEGER NOT NULL,
 parent_id TEXT NOT NULL DEFAULT '', jump_mode TEXT NOT NULL DEFAULT 'custom');
CREATE TABLE IF NOT EXISTS snippets(id TEXT PRIMARY KEY, name TEXT NOT NULL, body TEXT NOT NULL, tags TEXT NOT NULL DEFAULT '[]', created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS forwards(id TEXT PRIMARY KEY, name TEXT NOT NULL, kind TEXT NOT NULL, host_id TEXT NOT NULL, bind_addr TEXT NOT NULL, bind_port INTEGER NOT NULL, dest_host TEXT NOT NULL DEFAULT '', dest_port INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS conn_history(id INTEGER PRIMARY KEY AUTOINCREMENT, host_id TEXT NOT NULL, host_label TEXT NOT NULL, kind TEXT NOT NULL, started INTEGER NOT NULL, ended INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'ok', detail TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS cmd_history(id INTEGER PRIMARY KEY AUTOINCREMENT, host_id TEXT NOT NULL, hash TEXT NOT NULL, cmd BLOB NOT NULL, count INTEGER NOT NULL DEFAULT 1, last_used INTEGER NOT NULL, UNIQUE(host_id, hash));`); err != nil {
		return err
	}
	if db == nil {
		return errors.New("nil db")
	}
	return nil
}
