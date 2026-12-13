package schema

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// Deploying is copying a binary over the old one and restarting, so
// Apply runs unattended against every customer's live database. There
// is nobody watching it and no second tool on the box to repair it: a
// migration that fails halfway, or that only works on a database
// shaped like the developer's, takes a school offline until somebody
// notices.
//
// With one deployment that is an evening. With ten it is ten evenings,
// which is the thing these tests exist to prevent.

// atVersionOne builds a database holding only the baseline, the way a
// school stood before the migrations that followed it.
func atVersionOne(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("ledger: %v", err)
	}
	found, err := migrationFiles()
	if err != nil {
		t.Fatalf("migrations: %v", err)
	}
	for _, m := range found {
		if m.version != 1 {
			continue
		}
		if _, err := db.Exec(m.body); err != nil {
			t.Fatalf("applying the baseline: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (version, name, applied_at)
		                      VALUES (?, ?, '2024-01-01')`, m.version, m.name); err != nil {
			t.Fatalf("recording the baseline: %v", err)
		}
		return
	}
	t.Fatal("no migration numbered 1")
}

func openAt(t *testing.T, name string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// Restarting the app must not re-run anything. Every deploy calls
// Apply, and most deploys carry no schema change at all.
func TestApplyingTwiceChangesNothing(t *testing.T) {
	db := openAt(t, "twice.db")

	if err := Apply(db); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	var first int
	db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&first)

	for i := 0; i < 3; i++ {
		if err := Apply(db); err != nil {
			t.Fatalf("apply %d: %v — a restart would fail to boot", i+2, err)
		}
	}

	var after int
	db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&after)
	if after != first {
		t.Errorf("migrations recorded went from %d to %d; a restart re-ran one",
			first, after)
	}
}

// The real upgrade: a database already holding a school's bookings,
// brought forward by a binary that knows about more migrations than
// it does. Nothing may be lost.
func TestAnExistingSchoolsDataSurvivesAnUpgrade(t *testing.T) {
	db := openAt(t, "upgrade.db")

	// A genuinely old database: migration 001 and nothing after it,
	// which is what a school that has not been deployed to in months
	// actually looks like. Deleting ledger rows instead would leave the
	// later columns in place and test nothing.
	atVersionOne(t, db)

	// A school mid-life: a tenant, an instructor, a client, a booking.
	for _, stmt := range []string{
		`INSERT INTO tenants (id, name, slug, timezone)
		 VALUES ('t_up', 'Upgrade School', 'upgrade', 'Australia/Melbourne')`,
		`INSERT INTO user (id, email, name, email_verified, created_at, updated_at)
		 VALUES ('u_up', 'up@up.com', 'Up', 1, '2024-01-01', '2024-01-01')`,
		`INSERT INTO instructors (id, tenant_id, name, email, role, user_id, hourly_rate)
		 VALUES ('i_up', 't_up', 'Ida Up', 'up@up.com', 'owner', 'u_up', 88)`,
		`INSERT INTO clients (id, tenant_id, name, email, phone)
		 VALUES ('c_up', 't_up', 'Carl Up', 'carl@up.com', '0400')`,
		`INSERT INTO bookings (id, tenant_id, instructor_id, client_id,
		                       start_time, end_time, price, status, created_at)
		 VALUES ('b_up', 't_up', 'i_up', 'c_up', '2097-01-01T09:00',
		         '2097-01-01T10:00', 88, 'confirmed', '2024-01-01T09:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seeding: %v\n%s", err, stmt)
		}
	}

	if err := Apply(db); err != nil {
		t.Fatalf("upgrading an existing school: %v", err)
	}

	var price float64
	var status string
	if err := db.QueryRow(`SELECT price, status FROM bookings WHERE id = 'b_up'`).
		Scan(&price, &status); err != nil {
		t.Fatalf("the booking did not survive the upgrade: %v", err)
	}
	if price != 88 || status != "confirmed" {
		t.Errorf("booking came back as %v/%s, want 88/confirmed", price, status)
	}

	var rate float64
	db.QueryRow(`SELECT hourly_rate FROM instructors WHERE id = 'i_up'`).Scan(&rate)
	if rate != 88 {
		t.Errorf("hourly rate came back as %v, want 88", rate)
	}

	var tz string
	db.QueryRow(`SELECT timezone FROM tenants WHERE id = 't_up'`).Scan(&tz)
	if tz != "Australia/Melbourne" {
		t.Errorf("timezone came back as %q", tz)
	}
}

// The columns the booking rules live in are nullable on purpose: an
// upgraded school has no values for them and must keep behaving
// exactly as its binary says until somebody sets one.
func TestAnUpgradedSchoolHasNoBookingRulesOfItsOwn(t *testing.T) {
	db := openAt(t, "rules.db")
	if err := Apply(db); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO tenants (id, name, slug, timezone)
	                      VALUES ('t_r', 'R', 'r', 'UTC')`); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var notice, window, buffer sql.NullFloat64
	if err := db.QueryRow(`SELECT minimum_notice_hours, booking_window_days,
	                       travel_buffer_minutes FROM tenants WHERE id = 't_r'`).
		Scan(&notice, &window, &buffer); err != nil {
		t.Fatalf("reading the rule columns: %v", err)
	}
	for name, v := range map[string]sql.NullFloat64{
		"minimum_notice_hours": notice,
		"booking_window_days":  window, "travel_buffer_minutes": buffer,
	} {
		if v.Valid {
			t.Errorf("%s defaulted to %v; an upgrade changed how the school "+
				"takes bookings without anyone asking", name, v.Float64)
		}
	}
}

// Every migration is numbered and recorded by that number. Two files
// sharing one would mean the second never runs on a database that
// already has the first — and would run on a fresh one, so the two
// would drift apart silently.
func TestEveryMigrationHasItsOwnNumber(t *testing.T) {
	found, err := migrationFiles()
	if err != nil {
		t.Fatalf("reading migrations: %v", err)
	}
	seen := map[int]string{}
	for _, m := range found {
		if prev, dup := seen[m.version]; dup {
			t.Errorf("%s and %s are both numbered %d", prev, m.name, m.version)
		}
		seen[m.version] = m.name
	}
	if len(seen) == 0 {
		t.Fatal("no migrations found; the embed pattern is wrong")
	}
}
