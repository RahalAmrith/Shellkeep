package main

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// ---- container: magic | T | MKiB | P | salt | nonce | XChaCha20-Poly1305(gzip(JSON snapshot)) ----
const containerMagic = "ESSHVLT1"

type kdfParams struct {
	T    uint32
	MKiB uint32
	P    uint8
}

// kdfOverride lets tests use cheap parameters.
var kdfOverride *kdfParams

func defaultKDF() kdfParams {
	if kdfOverride != nil {
		return *kdfOverride
	}
	return kdfParams{T: 3, MKiB: 128 * 1024, P: 4}
}

func deriveKey(pw string, salt []byte, k kdfParams) []byte {
	return argon2.IDKey([]byte(pw), salt, k.T, k.MKiB, k.P, 32)
}

func headerBytes(k kdfParams, salt []byte) []byte {
	h := make([]byte, 0, 8+4+4+1+16)
	h = append(h, containerMagic...)
	h = binary.BigEndian.AppendUint32(h, k.T)
	h = binary.BigEndian.AppendUint32(h, k.MKiB)
	h = append(h, k.P)
	return append(h, salt...)
}

func sealContainer(plain, key, salt []byte, k kdfParams) ([]byte, error) {
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write(plain)
	w.Close()
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	hdr := headerBytes(k, salt)
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce)
	out := append(append([]byte{}, hdr...), nonce...)
	return aead.Seal(out, nonce, gz.Bytes(), hdr), nil
}

var errBadPassword = errors.New("wrong password, or the file is damaged")

type opened struct {
	plain []byte
	key   []byte
	salt  []byte
	kdf   kdfParams
}

func openContainer(data []byte, pw string) (*opened, error) {
	const hl = 8 + 4 + 4 + 1 + 16
	if len(data) < hl+24+16 || string(data[:8]) != containerMagic {
		return nil, errors.New("not an Shellkeep vault file")
	}
	k := kdfParams{T: binary.BigEndian.Uint32(data[8:12]), MKiB: binary.BigEndian.Uint32(data[12:16]), P: data[16]}
	if k.T == 0 || k.T > 20 || k.MKiB < 8 || k.MKiB > 1<<20 || k.P == 0 {
		return nil, errors.New("vault file has unsupported key-derivation settings")
	}
	salt := data[17:hl]
	key := deriveKey(pw, salt, k)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := data[hl : hl+aead.NonceSize()]
	gz, err := aead.Open(nil, nonce, data[hl+aead.NonceSize():], data[:hl])
	if err != nil {
		return nil, errBadPassword
	}
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	plain, err := io.ReadAll(io.LimitReader(r, 512<<20))
	if err != nil {
		return nil, err
	}
	return &opened{plain: plain, key: key, salt: append([]byte(nil), salt...), kdf: k}, nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vault-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	os.Chmod(tmp.Name(), 0o600)
	if _, err := os.Stat(path); err == nil {
		os.Remove(path + ".bak")
		os.Rename(path, path+".bak") // keep the previous version as a safety net
	}
	return os.Rename(tmp.Name(), path)
}

// ---- snapshot ----
type tableData struct {
	Cols []string `json:"cols"`
	Rows [][]any  `json:"rows"`
}

type Snapshot struct {
	Version int                  `json:"version"`
	Kind    string               `json:"kind"` // vault | bundle
	VKey    string               `json:"vkey,omitempty"`
	Created int64                `json:"created"`
	Creds   bool                 `json:"credentials"`
	Tables  map[string]tableData `json:"tables"`
}

func encCell(v any) any {
	if b, ok := v.([]byte); ok {
		return map[string]string{"$b": base64.StdEncoding.EncodeToString(b)}
	}
	return v
}

func decCell(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		f, _ := x.Float64()
		return f
	case map[string]string:
		if s, ok := x["$b"]; ok {
			b, _ := base64.StdEncoding.DecodeString(s)
			return b
		}
	case map[string]any:
		if s, ok := x["$b"].(string); ok {
			b, _ := base64.StdEncoding.DecodeString(s)
			return b
		}
	}
	return v
}

func dumpTable(db *sql.DB, name string) (tableData, error) {
	rows, err := db.Query(`SELECT * FROM ` + name)
	if err != nil {
		return tableData{}, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	td := tableData{Cols: cols, Rows: [][]any{}}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return td, err
		}
		for i := range vals {
			vals[i] = encCell(vals[i])
		}
		td.Rows = append(td.Rows, vals)
	}
	return td, rows.Err()
}

func parseSnapshot(plain []byte) (*Snapshot, error) {
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.UseNumber()
	var s Snapshot
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("vault contents unreadable: %w", err)
	}
	if s.Version != 1 {
		return nil, fmt.Errorf("unsupported vault version %d (this app understands 1)", s.Version)
	}
	for _, t := range s.Tables {
		for _, r := range t.Rows {
			for i := range r {
				r[i] = decCell(r[i])
			}
		}
	}
	return &s, nil
}

func tableCols(db *sql.DB, name string) (map[string]bool, error) {
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]bool{}
	for rows.Next() {
		var c string
		rows.Scan(&c)
		m[c] = true
	}
	return m, nil
}

// insertRows inserts rows (only columns that exist in the current schema). mode: "" plain, "ignore", "replace".
func insertRows(db *sql.DB, name string, td tableData, mode string, fix func(col string, v any) any) (added int, err error) {
	have, err := tableCols(db, name)
	if err != nil {
		return 0, err
	}
	var idx []int
	var names []string
	for i, c := range td.Cols {
		if have[c] {
			idx = append(idx, i)
			names = append(names, c)
		}
	}
	if len(names) == 0 {
		return 0, nil
	}
	verb := "INSERT"
	if mode == "ignore" {
		verb = "INSERT OR IGNORE"
	} else if mode == "replace" {
		verb = "INSERT OR REPLACE"
	}
	q := fmt.Sprintf("%s INTO %s(%s) VALUES(%s)", verb, name, strings.Join(names, ","), strings.TrimSuffix(strings.Repeat("?,", len(names)), ","))
	for _, r := range td.Rows {
		args := make([]any, len(idx))
		for j, i := range idx {
			v := any(nil)
			if i < len(r) {
				v = r[i]
			}
			if fix != nil {
				v = fix(td.Cols[i], v)
			}
			args[j] = v
		}
		res, err := db.Exec(q, args...)
		if err != nil {
			return added, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
	}
	return added, nil
}
