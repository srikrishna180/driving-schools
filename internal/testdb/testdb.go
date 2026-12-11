// Package testdb gives each test package its own database.
//
// It builds one by running the app's own migrations and then loading the
// fixture committed beside this file.
// That is deliberate: the suite used to run only against a copy of the real
// app database, named by PORT_TEST_DB, and SKIPPED every database-backed
// test when that was unset. CI has no such copy and never will — it holds
// real customers — so CI skipped 175 of 340 tests and still printed "ok".
// A green tick that covers half the suite is worse than a red one.
//
// PORT_TEST_DB still works and still wins, for checking the port against
// real data on a machine that has it.
//
// `go test ./...` runs packages CONCURRENTLY, so each gets its own file
// under t.TempDir(). They used to share one, and a cleanup in one package
// deleted rows another was mid-way through asserting on — failures that
// came and went between runs, which is the worst kind, because it teaches
// people to re-run until green.
package testdb

import (
	"database/sql"
	_ "embed"
	"io"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/srikrishna180/driving-schools/internal/schema"
)

//go:embed seed.sql
var seedSQL string

// Open returns a path to a private database for this test.
func Open(t *testing.T) string {
	t.Helper()

	dest := filepath.Join(t.TempDir(), "app.db")

	if source := os.Getenv("PORT_TEST_DB"); source != "" {
		if err := copyFile(source, dest); err != nil {
			t.Fatalf("copying the test database: %v", err)
		}
		// The WAL and shared-memory files are not copied: SQLite rebuilds
		// them, and a stale -wal from another process would be read as
		// uncommitted data belonging to this copy.
		return dest
	}

	build(t, dest)
	return dest
}

// build creates the schema and fixture in a fresh file.
func build(t *testing.T, path string) {
	t.Helper()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("creating the test database: %v", err)
	}
	defer db.Close()

	// The same migrations the real app runs on boot, so a test can never
	// pass against a schema production does not have.
	if err := schema.Apply(db); err != nil {
		t.Fatalf("building the test schema: %v", err)
	}

	// Foreign keys off while loading: the fixture inserts in a readable
	// order rather than a topological one, and every reference it makes is
	// satisfied by the time the file is handed over.
	if _, err := db.Exec("PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatalf("test database pragma: %v", err)
	}
	if _, err := db.Exec(seedSQL); err != nil {
		t.Fatalf("loading the test fixture: %v", err)
	}
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(to)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
