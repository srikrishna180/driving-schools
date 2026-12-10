package store

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/testdb"
)

// Points at a copy of the TypeScript app's database. The port's whole premise
// is that both stacks read the same file, so this asserts the real schema
// rather than one invented for the test.
func testDB(t *testing.T) *DB {
	t.Helper()
	path := testdb.Open(t)
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestOpensTheExistingDatabase(t *testing.T) {
	db := testDB(t)

	var journal string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if journal != "wal" {
		t.Errorf("journal_mode = %s, want wal", journal)
	}

	var fk int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Error("foreign keys must be on; SQLite ignores them otherwise")
	}
}

func TestTheSchemaIsTheOneTheAppWrote(t *testing.T) {
	db := testDB(t)

	// A sample across the areas the port has to cover. If any is missing the
	// database is not the one this is meant to share.
	for _, table := range []string{
		"tenants", "instructors", "clients", "bookings",
		"availability_templates", "blocked_dates", "extra_availability",
		"account_credits", "cancellations", "activity_log",
	} {
		var n int
		err := db.QueryRow(
			"SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", table,
		).Scan(&n)
		if err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		if n != 1 {
			t.Errorf("table %s missing", table)
		}
	}
}

func TestReadsRowsTheTypeScriptAppWrote(t *testing.T) {
	db := testDB(t)

	var name, tz string
	err := db.QueryRow("SELECT name, timezone FROM tenants LIMIT 1").Scan(&name, &tz)
	if err != nil {
		t.Fatalf("read tenant: %v", err)
	}
	if name == "" || tz == "" {
		t.Fatal("tenant row is empty")
	}
	t.Logf("read tenant %q in %s", name, tz)

	// Stored times must still be the wall-clock strings the domain expects,
	// not something the driver has reinterpreted.
	var start string
	err = db.QueryRow("SELECT start_time FROM availability_templates LIMIT 1").Scan(&start)
	if err == nil && len(start) != len("09:00") {
		t.Errorf("start_time = %q, expected HH:MM", start)
	}
}

func TestTxRollsBackOnError(t *testing.T) {
	db := testDB(t)

	// A scratch table, so a rollback test can never touch booking data.
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS _tx_probe (id TEXT)"); err != nil {
		t.Fatalf("probe table: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS _tx_probe") })

	wantErr := errors.New("something went wrong after the write")
	err := db.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO _tx_probe (id) VALUES ('a')"); err != nil {
			return err
		}
		// The point: the write succeeded, then the operation failed. Half a
		// booking committed is worse than none.
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Tx returned %v, want the callback's error", err)
	}

	var n int
	if err := db.QueryRow("SELECT count(*) FROM _tx_probe").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d rows survived a rolled-back transaction", n)
	}
}

func TestTxCommitsOnSuccess(t *testing.T) {
	db := testDB(t)
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS _tx_probe (id TEXT)"); err != nil {
		t.Fatalf("probe table: %v", err)
	}
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS _tx_probe") })

	if err := db.Tx(func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO _tx_probe (id) VALUES ('b')")
		return err
	}); err != nil {
		t.Fatalf("Tx: %v", err)
	}

	var n int
	if err := db.QueryRow("SELECT count(*) FROM _tx_probe").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("committed row count = %d, want 1", n)
	}
}
