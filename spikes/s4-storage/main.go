package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
	_ "modernc.org/sqlite"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func keyringTest() {
	const svc, user = "entrassh-spike", "probe"
	for _, n := range []int{32, 2500, 3000, 4096, 8192} {
		v := strings.Repeat("a", n)
		err := keyring.Set(svc, user, v)
		got, gerr := keyring.Get(svc, user)
		fmt.Printf("keyring size=%d set_err=%v roundtrip_ok=%v get_err=%v\n", n, err, gerr == nil && got == v, gerr)
		_ = keyring.Delete(svc, user)
	}
	_, err := keyring.Get(svc, "missing")
	fmt.Printf("keyring missing -> err=%v is_notfound=%v\n", err, err == keyring.ErrNotFound)
}

func sqliteTest() {
	dir, _ := os.MkdirTemp("", "s4")
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "t.db")
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	w, err := sql.Open("sqlite", dsn)
	must(err)
	w.SetMaxOpenConns(1)
	r, err := sql.Open("sqlite", dsn)
	must(err)
	r.SetMaxOpenConns(4)
	_, err = w.Exec(`CREATE TABLE t(id INTEGER PRIMARY KEY, v TEXT NOT NULL) STRICT`)
	must(err)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	var reads, rerrs int64
	var mu sync.Mutex
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				var c int
				err := r.QueryRow(`SELECT count(*) FROM t`).Scan(&c)
				mu.Lock()
				reads++
				if err != nil {
					rerrs++
				}
				mu.Unlock()
			}
		}()
	}
	start := time.Now()
	var werrs int
	for i := 0; i < 10000; i++ {
		if _, err := w.Exec(`INSERT INTO t(v) VALUES (?)`, fmt.Sprint("row", i)); err != nil {
			werrs++
		}
	}
	el := time.Since(start)
	close(stop)
	wg.Wait()
	var ic string
	must(w.QueryRow(`PRAGMA integrity_check`).Scan(&ic))
	fmt.Printf("sqlite 10k single-row writes: %v (%.0f/s) write_errs=%d concurrent_reads=%d read_errs=%d integrity=%s\n", el, 10000/el.Seconds(), werrs, reads, rerrs, ic)
	// permissions
	st, _ := os.Stat(path)
	fmt.Printf("db file mode (default umask) = %v\n", st.Mode())
	must(os.Chmod(path, 0o600))
	var sv string
	must(w.QueryRow(`SELECT sqlite_version()`).Scan(&sv))
	fmt.Println("sqlite_version:", sv)
}

func main() {
	sqliteTest()
	keyringTest()
}
