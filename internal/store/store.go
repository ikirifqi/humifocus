// Package store is the only place SQL lives: it opens the SQLite database,
// applies the embedded migrations and answers every query the app needs.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var (
	// ErrNotFound reports that the requested row does not exist.
	ErrNotFound = errors.New("store: not found")
	// ErrEmailTaken reports that another user already has the email.
	ErrEmailTaken = errors.New("store: email taken")
)

// Store is an open humifocus database.
type Store struct {
	db *sql.DB
}

type migration struct {
	version int
	sql     string
}

// Open opens the database at path with one connection and migrates it.
// A database newer than this binary's migrations is refused.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := "file:" + path +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrateRetrying(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// migrateRetrying runs migrate, retrying while the file is busy. A brand-new
// file is converted to WAL by whichever connection gets there first; the
// other connection's BEGIN IMMEDIATE then answers SQLITE_BUSY without calling
// the busy handler, so busy_timeout alone does not cover two processes
// opening one fresh file at the same moment.
func (s *Store) migrateRetrying(ctx context.Context) error {
	const budget = 5 * time.Second
	deadline := time.Now().Add(budget)
	for wait := 5 * time.Millisecond; ; wait = min(2*wait, 250*time.Millisecond) {
		err := s.migrate(ctx)
		if !isBusy(err) || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(wait):
		}
	}
}

func isBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_BUSY
}

func (s *Store) migrate(ctx context.Context) error {
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}
	latest := len(migrations)
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var current int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
			return fmt.Errorf("store: read user_version: %w", err)
		}
		if current > latest {
			return fmt.Errorf("store: database schema version %d is newer than this binary's %d", current, latest)
		}
		if current == latest {
			return nil
		}
		for _, m := range migrations[current:] {
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				return fmt.Errorf("store: apply migration %04d: %w", m.version, err)
			}
		}
		// PRAGMA takes no bound parameters; latest is an int we computed.
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version = "+strconv.Itoa(latest)); err != nil {
			return fmt.Errorf("store: set user_version: %w", err)
		}
		return nil
	})
}

// loadMigrations returns the embedded NNNN_name.sql files, which must be
// numbered 1, 2, 3, ... with no gaps.
func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return nil, fmt.Errorf("store: read migrations: %w", err)
	}
	migrations := make([]migration, 0, len(entries))
	for i, e := range entries {
		prefix, _, found := strings.Cut(e.Name(), "_")
		version, err := strconv.Atoi(prefix)
		if !found || err != nil || version != i+1 {
			return nil, fmt.Errorf("store: migration %q is not numbered %04d", e.Name(), i+1)
		}
		body, err := fs.ReadFile(migrationFiles, "migrations/"+e.Name())
		if err != nil {
			return nil, fmt.Errorf("store: read migration %q: %w", e.Name(), err)
		}
		migrations = append(migrations, migration{version: version, sql: string(body)})
	}
	return migrations, nil
}

// inTx runs fn in one write transaction, committing when fn succeeds.
func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	if err := fn(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	return nil
}
