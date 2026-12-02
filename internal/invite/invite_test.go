package invite

import (
	"errors"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/testdb"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

func testDB(t *testing.T) (*store.DB, string) {
	t.Helper()
	path := testdb.Open(t)
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	var tenantID string
	db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)
	t.Cleanup(func() { db.Exec("DELETE FROM invitations WHERE email LIKE '%@invite.test'") })
	return db, tenantID
}

// newUser makes somebody who could accept an invitation.
func newUser(t *testing.T, db *store.DB, email string) string {
	t.Helper()
	id := domain.NewID()
	_, err := db.Exec(`
		INSERT INTO user (id, name, email, email_verified, created_at, updated_at)
		VALUES (?, 'Invite Test', ?, 1, ?, ?)`,
		id, email, time.Now().UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("user: %v", err)
	}
	t.Cleanup(func() {
		db.Exec("DELETE FROM instructors WHERE user_id = ?", id)
		db.Exec("DELETE FROM user WHERE id = ?", id)
	})
	return id
}

var now = time.Now()

func TestAnInvitationBecomesAStaffPlace(t *testing.T) {
	db, tenant := testDB(t)
	userID := newUser(t, db, "new@invite.test")

	token, err := Create(db, tenant, "new@invite.test", "instructor", "owner-id", now)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := Accept(db, token, userID, "new@invite.test", now); err != nil {
		t.Fatalf("accept: %v", err)
	}

	var role string
	if err := db.QueryRow("SELECT role FROM instructors WHERE user_id = ?", userID).
		Scan(&role); err != nil {
		t.Fatalf("no instructor row: %v", err)
	}
	if role != "instructor" {
		t.Errorf("role = %q", role)
	}
}

func TestAForwardedInvitationDoesNotMakeTheForwardeeStaff(t *testing.T) {
	// The invitation names an address. Without checking it against the
	// signed-in one, anybody who receives a forwarded email joins the
	// school.
	db, tenant := testDB(t)
	stranger := newUser(t, db, "stranger@invite.test")

	token, _ := Create(db, tenant, "intended@invite.test", "instructor", "owner-id", now)

	err := Accept(db, token, stranger, "stranger@invite.test", now)
	if !errors.Is(err, ErrWrongYou) {
		t.Fatalf("got %v, want ErrWrongYou", err)
	}

	var rows int
	db.QueryRow("SELECT count(*) FROM instructors WHERE user_id = ?", stranger).Scan(&rows)
	if rows != 0 {
		t.Fatal("a stranger became staff from a forwarded link")
	}
}

func TestAnInvitationIsSingleUse(t *testing.T) {
	db, tenant := testDB(t)
	userID := newUser(t, db, "once@invite.test")

	token, _ := Create(db, tenant, "once@invite.test", "instructor", "owner-id", now)
	if err := Accept(db, token, userID, "once@invite.test", now); err != nil {
		t.Fatalf("first accept: %v", err)
	}
	if err := Accept(db, token, userID, "once@invite.test", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("second accept gave %v, want ErrInvalid", err)
	}
}

func TestAcceptingTwiceNeverCreatesTwoInstructorRows(t *testing.T) {
	db, tenant := testDB(t)
	userID := newUser(t, db, "double@invite.test")

	token, _ := Create(db, tenant, "double@invite.test", "instructor", "owner-id", now)
	Accept(db, token, userID, "double@invite.test", now)
	Accept(db, token, userID, "double@invite.test", now)

	var rows int
	db.QueryRow("SELECT count(*) FROM instructors WHERE user_id = ?", userID).Scan(&rows)
	if rows != 1 {
		t.Fatalf("%d instructor rows for one person", rows)
	}
}

func TestAnExpiredInvitationIsRefused(t *testing.T) {
	db, tenant := testDB(t)
	userID := newUser(t, db, "stale@invite.test")

	token, _ := Create(db, tenant, "stale@invite.test", "instructor", "owner-id", now)

	// Eight days on, past the seven-day life.
	late := now.Add(8 * 24 * time.Hour)
	if err := Accept(db, token, userID, "stale@invite.test", late); !errors.Is(err, ErrInvalid) {
		t.Fatalf("got %v, want ErrInvalid", err)
	}
}

func TestANewInvitationSupersedesTheOldOne(t *testing.T) {
	// Re-inviting somebody should leave one working link, not two.
	db, tenant := testDB(t)
	userID := newUser(t, db, "again@invite.test")

	first, _ := Create(db, tenant, "again@invite.test", "instructor", "owner-id", now)
	second, _ := Create(db, tenant, "again@invite.test", "instructor", "owner-id", now)

	if err := Accept(db, first, userID, "again@invite.test", now); !errors.Is(err, ErrInvalid) {
		t.Fatal("the superseded invitation still works")
	}
	if err := Accept(db, second, userID, "again@invite.test", now); err != nil {
		t.Fatalf("the current invitation failed: %v", err)
	}
}

func TestSomebodyTakenBackOnReactivatesTheirOldRow(t *testing.T) {
	// Their past lessons point at the original row, and
	// instructors_user_id_unique forbids a second one anyway.
	db, tenant := testDB(t)
	userID := newUser(t, db, "returning@invite.test")

	original := domain.NewID()
	_, err := db.Exec(`
		INSERT INTO instructors (id, tenant_id, user_id, name, email, role,
		                         takes_bookings, hourly_rate, deactivated_at)
		VALUES (?, ?, ?, 'Returning Person', 'returning@invite.test', 'instructor', 1, 70, ?)`,
		original, tenant, userID, "2026-01-01")
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	token, _ := Create(db, tenant, "returning@invite.test", "instructor", "owner-id", now)
	if err := Accept(db, token, userID, "returning@invite.test", now); err != nil {
		t.Fatalf("accept: %v", err)
	}

	var id string
	var deactivated any
	db.QueryRow("SELECT id, deactivated_at FROM instructors WHERE user_id = ?", userID).
		Scan(&id, &deactivated)
	if id != original {
		t.Fatalf("a second row was created (%s), losing their history", id)
	}
	if deactivated != nil {
		t.Error("the row was not reactivated")
	}
}

func TestInvitingSomebodyWhoAlreadyWorksHereIsRefused(t *testing.T) {
	db, tenant := testDB(t)
	userID := newUser(t, db, "existing@invite.test")

	_, err := db.Exec(`
		INSERT INTO instructors (id, tenant_id, user_id, name, email, role,
		                         takes_bookings, hourly_rate)
		VALUES (?, ?, ?, 'Existing', 'existing@invite.test', 'instructor', 1, 70)`,
		domain.NewID(), tenant, userID)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	if _, err := Create(db, tenant, "existing@invite.test", "instructor", "owner-id", now); !errors.Is(err, ErrAlready) {
		t.Fatalf("got %v, want ErrAlready", err)
	}
}

func TestAnUnknownRoleIsRefused(t *testing.T) {
	db, tenant := testDB(t)
	if _, err := Create(db, tenant, "role@invite.test", "superuser", "owner-id", now); err == nil {
		t.Fatal("an arbitrary role was accepted")
	}
}
