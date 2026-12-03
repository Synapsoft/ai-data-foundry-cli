// Package state is a local store that remembers files aidf has already submitted.
// The key is (file SHA-256, project) and the value is the document_uuid and the last result.
// Multiple goroutines in one process and overlapping cron processes share it, so it uses SQLite (WAL, busy timeout).
package state

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // pure Go driver, keeps CGO_ENABLED=0 builds
)

// FileName is the DB file name inside the state directory.
const FileName = "state.db"

const schema = `CREATE TABLE IF NOT EXISTS documents (
	sha256        TEXT NOT NULL,
	project       TEXT NOT NULL,
	document_uuid TEXT NOT NULL,
	outcome       TEXT NOT NULL,
	updated_at    TEXT NOT NULL,
	PRIMARY KEY (sha256, project)
)`

// Entry is one stored row.
type Entry struct {
	DocumentUUID string
	Outcome      string
	UpdatedAt    time.Time
}

// Store is a state DB connection. Safe for concurrent use by multiple goroutines.
type Store struct {
	db *sql.DB
}

// Open opens dir/state.db (creating it if missing).
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create state directory: %w", err)
	}
	// Put busy_timeout first: if another process is switching to WAL or writing, the later pragmas must wait.
	dsn := filepath.Join(dir, FileName) + "?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open state DB: %w", err)
	}
	// Serialize writes within the process through one connection. Across processes, SQLite file locks and busy_timeout handle it.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to initialize state DB (%s): %w", dir, err)
	}
	return &Store{db: db}, nil
}

// Close closes the DB.
func (s *Store) Close() error { return s.db.Close() }

// Lookup finds the record for (hash, project). If none, ok=false.
func (s *Store) Lookup(ctx context.Context, hash, project string) (e Entry, ok bool, err error) {
	var updated string
	err = s.db.QueryRowContext(ctx,
		`SELECT document_uuid, outcome, updated_at FROM documents WHERE sha256 = ? AND project = ?`,
		hash, project).Scan(&e.DocumentUUID, &e.Outcome, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, fmt.Errorf("failed to read state: %w", err)
	}
	e.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return e, true, nil
}

// Record overwrites the uuid and result for (hash, project).
func (s *Store) Record(ctx context.Context, hash, project, uuid, outcome string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO documents (sha256, project, document_uuid, outcome, updated_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (sha256, project) DO UPDATE SET
		   document_uuid = excluded.document_uuid, outcome = excluded.outcome, updated_at = excluded.updated_at`,
		hash, project, uuid, outcome, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("failed to write state: %w", err)
	}
	return nil
}

// HashFile returns the hex SHA-256 of the file contents.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
