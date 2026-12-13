package auth

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Account creation for somebody joining with an invitation.
//
// There is deliberately no self-serve sign-up: one deployment is one
// school, and the only people who should ever get an account are the ones
// its owner invited. Until now that meant staff could not get an account
// at all unless they happened to have a Google login — the invitation
// page offered "create an account" and the route did not exist.

// ErrEmailTaken means somebody already has an account on that address.
//
// The caller must send them to sign in instead of setting a password.
// Accepting a password here would turn an invitation token into a way to
// take over an existing account.
var ErrEmailTaken = errors.New("that address already has an account")

// CreateUserWithPassword makes a user row and its credential.
//
// The address is the caller's to decide and must come from the invitation,
// never from the submitted form — the form is the one thing an attacker
// controls.
func (m *Manager) CreateUserWithPassword(name, email, password string, now time.Time) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return "", errors.New("no address")
	}

	var existing string
	err := m.db.QueryRow("SELECT id FROM user WHERE lower(email) = ?", email).Scan(&existing)
	if err == nil {
		return "", ErrEmailTaken
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	userID, err := newToken()
	if err != nil {
		return "", err
	}
	if _, err := m.db.Exec(`
		INSERT INTO user (id, name, email, email_verified, created_at, updated_at)
		VALUES (?, ?, ?, 0, ?, ?)`,
		userID, strings.TrimSpace(name), email,
		now.UnixMilli(), now.UnixMilli()); err != nil {
		return "", err
	}

	salt, err := newSalt()
	if err != nil {
		return "", err
	}
	accountID, err := newToken()
	if err != nil {
		return "", err
	}
	if _, err := m.db.Exec(`
		INSERT INTO account (id, account_id, provider_id, user_id, password, created_at, updated_at)
		VALUES (?, ?, 'credential', ?, ?, ?, ?)`,
		accountID, userID, userID, HashPassword(password, salt),
		now.UnixMilli(), now.UnixMilli()); err != nil {
		return "", err
	}

	return userID, nil
}

// HasAccount says whether an address already has a user row. The
// invitation page needs it to decide between offering a password and
// sending somebody to sign in.
func (m *Manager) HasAccount(email string) bool {
	var id string
	err := m.db.QueryRow("SELECT id FROM user WHERE lower(email) = ?",
		strings.ToLower(strings.TrimSpace(email))).Scan(&id)
	return err == nil
}

// HasPassword says whether this user has a password at all.
//
// A Google-only account has a user row and a google account row, but no
// credential row — there is no current password to ask for, and offering
// a change form would ask for one that never existed. Those people set a
// password through the reset flow instead.
func (m *Manager) HasPassword(userID string) bool {
	var n int
	// A credential row with no password in it is not a password. Rows
	// like that exist, and reading one as "has a password" offered a
	// change form that could only ever fail.
	m.db.QueryRow(
		`SELECT count(*) FROM account
		  WHERE user_id = ? AND provider_id = 'credential'
		    AND password IS NOT NULL AND password != ''`,
		userID).Scan(&n)
	return n > 0
}

// ErrWrongPassword is a current password that does not match.
var ErrWrongPassword = errors.New("auth: current password is wrong")

// ChangePassword replaces a password, checking the current one first.
//
// Knowing the session is not enough: a borrowed laptop should not be a
// way to lock the owner out of their own account.
func (m *Manager) ChangePassword(userID, current, next string, now time.Time) error {
	var stored string
	// COALESCE: a credential row can hold a NULL password, and scanning
	// that into a string is an error, not a wrong password. It reached
	// the user as "couldn't change your password just now".
	err := m.db.QueryRow(
		`SELECT COALESCE(password, '') FROM account
		  WHERE user_id = ? AND provider_id = 'credential'`,
		userID).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWrongPassword
	}
	if err != nil {
		return err
	}
	if !VerifyPassword(stored, current) {
		return ErrWrongPassword
	}

	salt, err := newSalt()
	if err != nil {
		return err
	}
	_, err = m.db.Exec(
		`UPDATE account SET password = ?, updated_at = ?
		  WHERE user_id = ? AND provider_id = 'credential'`,
		HashPassword(next, salt), now.UnixMilli(), userID)
	return err
}
