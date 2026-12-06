package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"

	_ "modernc.org/sqlite"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "humifocus.db")
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func pragmaInt(t *testing.T, s *Store, name string) int {
	t.Helper()
	var v int
	if err := s.db.QueryRowContext(t.Context(), "PRAGMA "+name).Scan(&v); err != nil {
		t.Fatalf("PRAGMA %s: %v", name, err)
	}
	return v
}

func schema(t *testing.T, s *Store) string {
	t.Helper()
	var out string
	err := s.db.QueryRowContext(t.Context(),
		"SELECT group_concat(sql, ';') FROM (SELECT sql FROM sqlite_schema ORDER BY name)").Scan(&out)
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	return out
}

// latestVersion is the schema version of a fully migrated database.
func latestVersion(t *testing.T) int {
	t.Helper()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	return len(migrations)
}

func TestOpenMigratesFreshFileOnce(t *testing.T) {
	s, path := openTemp(t)
	latest := latestVersion(t)
	if got := pragmaInt(t, s, "user_version"); got != latest {
		t.Fatalf("user_version = %d, want %d", got, latest)
	}
	before := schema(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	again, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = again.Close() })
	if got := pragmaInt(t, again, "user_version"); got != latest {
		t.Fatalf("user_version after reopen = %d, want %d", got, latest)
	}
	if after := schema(t, again); after != before {
		t.Fatalf("schema changed on reopen:\nbefore %s\nafter  %s", before, after)
	}
}

func TestOpenSetsPragmas(t *testing.T) {
	s, _ := openTemp(t)
	var mode string
	if err := s.db.QueryRowContext(t.Context(), "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
	if got := pragmaInt(t, s, "foreign_keys"); got != 1 {
		t.Fatalf("foreign_keys = %d, want 1", got)
	}
}

func TestOpenRefusesNewerDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "newer.db")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(t.Context(), "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(t.Context(), path)
	if err == nil {
		_ = s.Close()
		t.Fatal("Open accepted a database at user_version 99")
	}
	t.Logf("refused as expected: %v", err)
}

func TestOpenRacingOnFreshFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "race.db")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	stores := make([]*Store, 2)
	for i := range 2 {
		wg.Go(func() { stores[i], errs[i] = Open(context.Background(), path) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("Open %d: %v", i, err)
		}
		t.Cleanup(func() { _ = stores[i].Close() })
	}
	if got, want := pragmaInt(t, stores[0], "user_version"), latestVersion(t); got != want {
		t.Fatalf("user_version = %d, want %d", got, want)
	}
	var tables int
	err := stores[1].db.QueryRowContext(t.Context(),
		"SELECT count(*) FROM sqlite_schema WHERE type = 'table'").Scan(&tables)
	if err != nil {
		t.Fatal(err)
	}
	if tables != 6 {
		t.Fatalf("tables = %d, want 6", tables)
	}
}
