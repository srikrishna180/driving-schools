package schema

import (
	"database/sql"
	"io"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"testing"
)

// Migrating a database that predates migrations must be a no-op plus the
// new column — not a rebuild, and certainly not a data loss. Runs only
// when LIVE_DB_COPY points at a copy of a real database.
func TestMigratingARealDatabaseKeepsItsData(t *testing.T) {
	src := os.Getenv("LIVE_DB_COPY")
	if src == "" {
		t.Skip("set LIVE_DB_COPY to a copy of a pre-migrations database")
	}

	dst := filepath.Join(t.TempDir(), "app.db")
	in, err := os.Open(src)
	if err != nil {
		t.Fatalf("open source: %v", err)
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create copy: %v", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatalf("copy: %v", err)
	}
	out.Close()

	before := counts(t, dst)

	db, err := openAndApply(t, dst)
	if err != nil {
		t.Fatalf("Open ran migrations and failed: %v", err)
	}
	defer db.Close()

	var col int
	db.QueryRow(`SELECT count(*) FROM pragma_table_info('bookings')
	             WHERE name = 'reminder_sent_at'`).Scan(&col)
	if col != 1 {
		t.Error("reminder_sent_at was not added")
	}

	after := counts(t, dst)
	for table, n := range before {
		if after[table] != n {
			t.Errorf("%s went from %d rows to %d", table, n, after[table])
		}
	}

	// Running again must change nothing.
	db2, err := openAndApply(t, dst)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	db2.Close()
}

func counts(t *testing.T, path string) map[string]int {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("counting: %v", err)
	}
	defer db.Close()

	out := map[string]int{}
	for _, table := range []string{"clients", "bookings", "instructors", "account_credits", "user"} {
		var n int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err == nil {
			out[table] = n
		}
	}
	return out
}

// openAndApply is what store.Open does, without importing store.
func openAndApply(t *testing.T, path string) (*sql.DB, error) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if err := Apply(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
