package auth

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Password resets.
//
// Stored in better-auth's own `verification` table and in its exact shape,
// so a link minted by either stack is honoured by the other while both are
// running:
//
//	identifier  "reset-password:<token>"
//	value       the user id
//	expires_at  epoch milliseconds, as TEXT
//
// The token is single-use. It is deleted the moment it is spent, so a reset
// link forwarded, logged or left in a browser history cannot be replayed.

// ResetLifetime matches what better-auth uses. Long enough to find the
// email, short enough that an old one in an inbox is useless.
const ResetLifetime = time.Hour

const resetPrefix = "reset-password:"

var (
	// ErrResetInvalid covers a token that is wrong, already spent, or
	// expired. One answer for all three: distinguishing them tells someone
	// holding a stale link whether it was ever real.
	ErrResetInvalid = errors.New("that reset link is no longer valid")
)

// CreateResetToken issues a reset for an email address, if it exists.
//
// Returns an empty token for an unknown address rather than an error. The
// caller must behave identically either way — saying "no such account"
// turns the form into a way to discover who has one.
func (m *Manager) CreateResetToken(email string, now time.Time) (token, userID string, err error) {
	err = m.db.QueryRow(
		"SELECT id FROM user WHERE lower(email) = ?", strings.ToLower(strings.TrimSpace(email)),
	).Scan(&userID)

	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}

	token, err = newToken()
	if err != nil {
		return "", "", err
	}

	id, err := newToken()
	if err != nil {
		return "", "", err
	}

	_, err = m.db.Exec(`
		INSERT INTO verification (id, identifier, value, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id, resetPrefix+token, userID,
		strconv.FormatInt(now.Add(ResetLifetime).UnixMilli(), 10),
		strconv.FormatInt(now.UnixMilli(), 10),
		strconv.FormatInt(now.UnixMilli(), 10),
	)
	return token, userID, err
}

// SpendResetToken exchanges a token for the user it belongs to, consuming
// it in the process.
//
// The row is deleted whether or not it had expired: a token presented once
// is spent, so a race between two tabs cannot reset a password twice.
func (m *Manager) SpendResetToken(token string, now time.Time) (string, error) {
	if token == "" {
		return "", ErrResetInvalid
	}

	var userID, expiresAt string
	err := m.db.QueryRow(
		"SELECT value, expires_at FROM verification WHERE identifier = ?", resetPrefix+token,
	).Scan(&userID, &expiresAt)

	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrResetInvalid
	}
	if err != nil {
		return "", err
	}

	// Gone either way.
	m.db.Exec("DELETE FROM verification WHERE identifier = ?", resetPrefix+token)

	ms, err := strconv.ParseInt(expiresAt, 10, 64)
	if err != nil || now.After(time.UnixMilli(ms)) {
		return "", ErrResetInvalid
	}
	return userID, nil
}

// ResetTokenUsable says whether a token would be accepted, without
// spending it.
//
// The page that asks for a new password needs this: it used to render the
// form for any token at all, so somebody clicking a week-old link from
// their inbox was shown a cheerful "Choose a new password", picked one,
// submitted it, and only then was told the link was dead.
//
// Deliberately does not delete the row — merely opening the page must not
// burn the token, or the form could never be submitted.
func (m *Manager) ResetTokenUsable(token string, now time.Time) bool {
	if token == "" {
		return false
	}
	var expiresAt string
	err := m.db.QueryRow(
		"SELECT expires_at FROM verification WHERE identifier = ?", resetPrefix+token,
	).Scan(&expiresAt)
	if err != nil {
		return false
	}
	ms, err := strconv.ParseInt(expiresAt, 10, 64)
	return err == nil && !now.After(time.UnixMilli(ms))
}

// SetPassword replaces somebody's password and ends every session they had.
//
// Revoking sessions is the point, not a side effect: if the reason for
// resetting is that somebody else knows the old password, the sessions they
// already hold are what actually needs taking away.
func (m *Manager) SetPassword(userID, password string, now time.Time) error {
	salt, err := newSalt()
	if err != nil {
		return err
	}

	res, err := m.db.Exec(`
		UPDATE account SET password = ?, updated_at = ?
		WHERE user_id = ? AND provider_id = 'credential'`,
		HashPassword(password, salt), now.UnixMilli(), userID)
	if err != nil {
		return err
	}

	// A social-only account has no credential row to update. Creating one
	// is right: "set a password" is exactly what somebody who signed up
	// with Google and now wants a password is asking for.
	if n, _ := res.RowsAffected(); n == 0 {
		id, err := newToken()
		if err != nil {
			return err
		}
		if _, err := m.db.Exec(`
			INSERT INTO account (id, account_id, provider_id, user_id, password, created_at, updated_at)
			VALUES (?, ?, 'credential', ?, ?, ?, ?)`,
			id, userID, userID, HashPassword(password, salt),
			now.UnixMilli(), now.UnixMilli(),
		); err != nil {
			return err
		}
	}

	return m.DestroyAllFor(userID)
}

// newSalt returns 16 random bytes as lowercase hex — the shape better-auth
// stores, and the shape HashPassword expects to use as a literal string.
func newSalt() (string, error) {
	const hexDigits = "0123456789abcdef"
	b := make([]byte, 32)
	for i := range b {
		n, err := randIndex(len(hexDigits))
		if err != nil {
			return "", err
		}
		b[i] = hexDigits[n]
	}
	return string(b), nil
}
