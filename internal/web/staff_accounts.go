package web

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/domain"
)

// Failures the owner is shown as they are written here; they describe
// what was typed, so they travel with the rule that rejected it.
var (
	errStaffEmailTaken = errors.New(
		"Somebody already has an account on that address. " +
			"If they are a learner, use a different address for their staff login.")
	errStaffAlready = errors.New("They are already on the team.")
)

// createStaffLogin makes an instructor's sign-in, there and then.
//
// This replaces invitations. A school of one to four people adds somebody
// standing next to them: an email that has to arrive, be found and be
// acted on before anybody can work is a day's delay and a support call
// when it lands in spam. The owner types a password and hands it over,
// and the instructor changes it from Settings.
//
// The address must be free. Attaching an instructor row to an existing
// learner's account would make one person both staff and customer —
// their learner pages would start redirecting to the dashboard, and
// their own bookings would become unreachable to them.
func (s *Server) createStaffLogin(tenantID, name, email, password, role string,
	now time.Time) error {

	name = strings.TrimSpace(name)
	email = strings.ToLower(strings.TrimSpace(email))

	if name == "" {
		return errors.New("Please give their name — it is what learners see.")
	}
	if !strings.Contains(email, "@") {
		return errors.New("Please give a valid email address.")
	}
	if len(password) < minPasswordLength {
		return errors.New("Please choose a password of at least 8 characters.")
	}
	if role != "instructor" && role != "owner" {
		return errors.New("Unknown role.")
	}

	// Deactivated staff included: taking somebody back reactivates the
	// row they already have, and this is not the screen for that.
	var existingID string
	err := s.db.QueryRow(`SELECT i.id FROM instructors i
	                      WHERE i.tenant_id = ? AND lower(i.email) = ?`,
		tenantID, email).Scan(&existingID)
	if err == nil {
		return errStaffAlready
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	if s.sessions.HasAccount(email) {
		return errStaffEmailTaken
	}

	userID, err := s.sessions.CreateUserWithPassword(name, email, password, now)
	if errors.Is(err, auth.ErrEmailTaken) {
		return errStaffEmailTaken
	}
	if err != nil {
		return err
	}

	// The account exists now but is nobody until this lands. If it
	// fails, take it back out: a user row with no instructor behind it
	// is an address that can sign in and reach nothing, and it would
	// block a second attempt on the same address.
	if _, err := s.db.Exec(`
		INSERT INTO instructors (
			id, tenant_id, user_id, name, email, role, takes_bookings, hourly_rate
		) VALUES (?, ?, ?, ?, ?, ?, 1, 0)`,
		domain.NewID(), tenantID, userID, name, email, role,
	); err != nil {
		s.db.Exec(`DELETE FROM account WHERE user_id = ?`, userID)
		s.db.Exec(`DELETE FROM user WHERE id = ?`, userID)
		return err
	}
	return nil
}

// resetStaffPassword sets a new password for somebody on the team.
//
// The owner creates these logins, so the owner has to be able to rescue
// one. Without it a forgotten instructor password has no answer inside
// the app: the reset email goes to an address they may no longer reach,
// and nobody else can let them back in.
//
// Every session of theirs ends. If the reason for resetting is that they
// have lost the device, or somebody else has it, leaving those sessions
// alive would make the reset pointless.
//
// It does not touch an owner other than themselves, and it cannot be
// used to take an account: the person doing it is already the owner, who
// can transfer ownership and read everything anyway.
func (s *Server) resetStaffPassword(tenantID, instructorID, password string,
	now time.Time) error {

	if len(password) < minPasswordLength {
		return errors.New("Please choose a password of at least 8 characters.")
	}

	var userID, role string
	err := s.db.QueryRow(
		`SELECT COALESCE(user_id, ''), role FROM instructors WHERE id = ? AND tenant_id = ?`,
		instructorID, tenantID).Scan(&userID, &role)
	if errors.Is(err, sql.ErrNoRows) {
		// Somebody else's record answers "not found", never "forbidden",
		// so the response cannot be used to probe which ids exist.
		return errors.New("Not found.")
	}
	if err != nil {
		return err
	}
	if userID == "" {
		return errors.New("They have no sign-in to reset.")
	}

	if !s.sessions.HasPassword(userID) {
		return errors.New("They sign in with Google, so there is no password to reset.")
	}

	// SetPassword ends every session of theirs as part of doing it,
	// which is the point rather than a side effect.
	return s.sessions.SetPassword(userID, password, now)
}
