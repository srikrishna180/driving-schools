package auth

import (
	"errors"
	"net/http/httptest"
	"regexp"
	"strconv"
	"testing"
	"time"
)

func TestGoCanSpendATokenBetterAuthCreated(t *testing.T) {
	// The interoperability that matters while both stacks run: a reset
	// email sent by one has to work when clicked against the other.
	db := testDB(t)
	m := NewManager(db, "test-secret")

	var userID string
	if err := db.QueryRow("SELECT id FROM user LIMIT 1").Scan(&userID); err != nil {
		t.Skipf("no user: %v", err)
	}

	// Written exactly as better-auth writes it: identifier
	// "reset-password:<token>", value the user id, expires_at epoch ms AS
	// TEXT. A number there instead of a string is the kind of thing that
	// works until SQLite's type affinity decides otherwise.
	now := time.Now()
	const token = "sv2FDWp0HxLuCCA61pjeDeTs"
	_, err := db.Exec(`
		INSERT INTO verification (id, identifier, value, expires_at, created_at, updated_at)
		VALUES ('ba-made', ?, ?, ?, ?, ?)`,
		resetPrefix+token, userID,
		strconv.FormatInt(now.Add(time.Hour).UnixMilli(), 10),
		strconv.FormatInt(now.UnixMilli(), 10),
		strconv.FormatInt(now.UnixMilli(), 10))
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM verification WHERE id = 'ba-made'") })

	got, err := m.SpendResetToken(token, now)
	if err != nil {
		t.Fatalf("Go could not spend better-auth's token: %v", err)
	}
	if got != userID {
		t.Fatalf("resolved %q, want %q", got, userID)
	}
}

func TestOurTokenHasTheShapeTheOtherStackReads(t *testing.T) {
	db := testDB(t)
	m := NewManager(db, "test-secret")

	var email string
	if err := db.QueryRow("SELECT email FROM user LIMIT 1").Scan(&email); err != nil {
		t.Skipf("no user: %v", err)
	}

	token, _, err := m.CreateResetToken(email, time.Now())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM verification WHERE identifier = ?", resetPrefix+token) })

	var identifier, expires string
	err = db.QueryRow(
		"SELECT identifier, expires_at FROM verification WHERE identifier = ?",
		resetPrefix+token).Scan(&identifier, &expires)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}

	if !regexp.MustCompile(`^reset-password:[A-Za-z0-9]+$`).MatchString(identifier) {
		t.Errorf("identifier = %q", identifier)
	}
	// Epoch milliseconds as a decimal string, like the existing rows.
	if !regexp.MustCompile(`^\d{13}$`).MatchString(expires) {
		t.Errorf("expires_at = %q, not epoch milliseconds", expires)
	}
}

func TestATokenIsSingleUse(t *testing.T) {
	// A reset link gets forwarded, logged by a mail scanner, and left in a
	// browser history. Spending it must make every copy useless.
	db := testDB(t)
	m := NewManager(db, "test-secret")

	var email string
	if err := db.QueryRow("SELECT email FROM user LIMIT 1").Scan(&email); err != nil {
		t.Skipf("no user: %v", err)
	}

	token, _, _ := m.CreateResetToken(email, time.Now())
	if _, err := m.SpendResetToken(token, time.Now()); err != nil {
		t.Fatalf("first use failed: %v", err)
	}
	if _, err := m.SpendResetToken(token, time.Now()); !errors.Is(err, ErrResetInvalid) {
		t.Fatal("the same token worked twice")
	}
}

func TestAnExpiredTokenIsRefusedAndConsumed(t *testing.T) {
	db := testDB(t)
	m := NewManager(db, "test-secret")

	var email string
	if err := db.QueryRow("SELECT email FROM user LIMIT 1").Scan(&email); err != nil {
		t.Skipf("no user: %v", err)
	}

	now := time.Now()
	token, _, _ := m.CreateResetToken(email, now)

	// Two hours on, past the one-hour life.
	if _, err := m.SpendResetToken(token, now.Add(2*time.Hour)); !errors.Is(err, ErrResetInvalid) {
		t.Fatal("an expired token was accepted")
	}

	var left int
	db.QueryRow("SELECT count(*) FROM verification WHERE identifier = ?",
		resetPrefix+token).Scan(&left)
	if left != 0 {
		t.Error("an expired token was left in the table to be retried")
	}
}

func TestAnUnknownAddressLooksExactlyLikeAKnownOne(t *testing.T) {
	// No error, no token — the caller shows the same message either way,
	// so the form cannot be used to discover who has an account.
	db := testDB(t)
	m := NewManager(db, "test-secret")

	token, userID, err := m.CreateResetToken("nobody@nowhere.invalid", time.Now())
	if err != nil {
		t.Fatalf("an unknown address errored: %v", err)
	}
	if token != "" || userID != "" {
		t.Fatal("a token was issued for an address with no account")
	}
}

func TestResettingAPasswordEndsEverySession(t *testing.T) {
	// If the reason for resetting is that somebody else knows the old
	// password, the sessions they already hold are the thing that actually
	// needs taking away.
	db := testDB(t)
	m := NewManager(db, "test-secret")

	var userID, stored string
	err := db.QueryRow(`
		SELECT u.id, a.password FROM user u JOIN account a ON a.user_id = u.id
		WHERE a.provider_id = 'credential' AND a.password IS NOT NULL LIMIT 1`).
		Scan(&userID, &stored)
	if err != nil {
		t.Skipf("no credential account: %v", err)
	}
	t.Cleanup(func() {
		db.Exec("UPDATE account SET password = ? WHERE user_id = ? AND provider_id = 'credential'",
			stored, userID)
	})

	// Two live sessions.
	for i := 0; i < 2; i++ {
		if err := m.Create(httptest.NewRecorder(), userID); err != nil {
			t.Fatalf("session: %v", err)
		}
	}
	var before int
	db.QueryRow("SELECT count(*) FROM session WHERE user_id = ?", userID).Scan(&before)
	if before < 2 {
		t.Fatalf("expected at least 2 sessions, got %d", before)
	}

	if err := m.SetPassword(userID, "a new password", time.Now()); err != nil {
		t.Fatalf("set password: %v", err)
	}

	var after int
	db.QueryRow("SELECT count(*) FROM session WHERE user_id = ?", userID).Scan(&after)
	if after != 0 {
		t.Fatalf("%d sessions survived a password reset", after)
	}

	// And the new password works, in the stored format.
	var updated string
	db.QueryRow("SELECT password FROM account WHERE user_id = ? AND provider_id = 'credential'",
		userID).Scan(&updated)
	if !VerifyPassword(updated, "a new password") {
		t.Fatal("the new password does not verify")
	}
	if VerifyPassword(updated, "123") {
		t.Fatal("the old password still works")
	}
}

func TestANewSaltIsTheShapeTheHashExpects(t *testing.T) {
	// 32 lowercase hex characters, used as a literal string rather than
	// decoded — the detail that makes Go's hashes match better-auth's.
	s, err := newSalt()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(s) {
		t.Fatalf("salt = %q", s)
	}
}
