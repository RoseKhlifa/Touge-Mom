package questionbank

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// OpenQueryOnly opens an existing bank for reading, with up to conns
// concurrent connections, for a process other than the bank's writer. It runs
// no migrations: the writer, which opened the bank with Open, owns the schema.
// Every connection refuses writes (PRAGMA query_only), so the lookup methods
// work and every write method fails. The file is opened read-write only so
// that SQLite can share the write-ahead log with the writer, including while
// the writer restarts.
func OpenQueryOnly(path string, conns int) (*Store, error) {
	if path == "" || path == ":memory:" || strings.HasPrefix(path, "file:") {
		return nil, errors.New("query-only question bank needs a local filesystem path")
	}
	if conns < 1 {
		conns = 1
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("question bank path is not a regular file")
	}
	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // a Windows drive path
	}
	// mode=rw never creates the file; the pragmas apply to every connection.
	dsn := (&url.URL{Scheme: "file", Path: slashed, RawQuery: "mode=rw&_pragma=busy_timeout(5000)&_pragma=query_only(1)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(conns)
	db.SetMaxIdleConns(conns)
	var journal string
	if err = db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		db.Close()
		return nil, fmt.Errorf("open query-only question bank: %w", err)
	}
	if !strings.EqualFold(journal, "wal") {
		db.Close()
		return nil, fmt.Errorf("question bank is not in WAL mode (%s); open it with Open first", journal)
	}
	return &Store{db: db}, nil
}
