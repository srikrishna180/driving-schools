// Package testdb gives each test package its own copy of the database.
//
// Tests run against a copy of the real app database, because the point of
// the port is that both stacks share a schema and inventing one for tests
// would prove nothing. But `go test ./...` runs packages CONCURRENTLY, and
// they were all opening the same file: one package's cleanup deleted rows
// another was mid-way through asserting on. That produced failures that
// came and went between runs, which is the worst kind — it trains people
// to re-run until green.
//
// Each package now gets its own copy under t.TempDir(), so they cannot
// reach each other at all.
package testdb

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Open returns a private copy of the database named by PORT_TEST_DB, or
// skips the test when that is unset.
func Open(t *testing.T) string {
	t.Helper()

	source := os.Getenv("PORT_TEST_DB")
	if source == "" {
		t.Skip("set PORT_TEST_DB to a copy of the app database")
	}

	dest := filepath.Join(t.TempDir(), "app.db")
	if err := copyFile(source, dest); err != nil {
		t.Fatalf("copying the test database: %v", err)
	}

	// The WAL and shared-memory files are not copied: SQLite rebuilds them,
	// and a stale -wal from another process would be read as uncommitted
	// data belonging to this copy.
	return dest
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
