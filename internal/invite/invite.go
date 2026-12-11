// Package invite handles bringing staff onto a school.
//
// Single-use tokens in the `invitations` table rather than an organisation
// plugin: a school is a plain tenants row, and the invite is our own.
package invite

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Lifetime bounds how long an invitation stands. Long enough for somebody
// to get around to it, short enough that a forwarded email from last year
// is not a way into the school.
const Lifetime = 7 * 24 * time.Hour

var (
	ErrInvalid  = errors.New("that invitation is no longer valid")
	ErrWrongYou = errors.New("that invitation was sent to a different email address")
	ErrAlready  = errors.New("that person is already staff here")
)

// Invitation is a pending offer of a staff place.
type Invitation struct {
	ID    string
	Email string
	Role  string
}

// Create issues an invitation.
//
// The invitation names an email address, and accepting it checks the
// signed-in address against that. Without the check, a forwarded link lets
// anybody become staff.
func Create(db *store.DB, tenantID, email, role, invitedByUserID string, now time.Time) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return "", errors.New("an invitation needs an email address")
	}
	if role != "owner" && role != "instructor" {
		return "", errors.New("unknown role")
	}

	// Already staff here? Re-inviting would create a second instructor row
	// for one person, which the unique index forbids anyway — better to
	// say so than to fail at acceptance.
	var existing int
	db.QueryRow(`
		SELECT count(*) FROM instructors i JOIN user u ON u.id = i.user_id
		WHERE i.tenant_id = ? AND lower(u.email) = ? AND i.deactivated_at IS NULL`,
		tenantID, email).Scan(&existing)
	if existing > 0 {
		return "", ErrAlready
	}

	token, err := randomToken()
	if err != nil {
		return "", err
	}

	// Supersede any outstanding invitation for the same address, so the
	// most recent link is the only one that works.
	db.Exec("DELETE FROM invitations WHERE tenant_id = ? AND lower(email) = ? AND accepted_at IS NULL",
		tenantID, email)

	_, err = db.Exec(`
		INSERT INTO invitations (id, tenant_id, email, role, token, invited_by_user_id, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		domain.NewID(), tenantID, email, role, token, invitedByUserID,
		strconv.FormatInt(now.Add(Lifetime).UnixMilli(), 10))

	return token, err
}

// Resolve reads a pending invitation without consuming it, so the page can
// show who it is for before anybody signs in.
func Resolve(db *store.DB, token string, now time.Time) (Invitation, error) {
	var inv Invitation
	var expiresAt string
	var accepted sql.NullString

	err := db.QueryRow(`
		SELECT id, email, role, expires_at, accepted_at
		FROM invitations WHERE token = ?`, token,
	).Scan(&inv.ID, &inv.Email, &inv.Role, &expiresAt, &accepted)

	if errors.Is(err, sql.ErrNoRows) {
		return inv, ErrInvalid
	}
	if err != nil {
		return inv, err
	}
	if accepted.Valid && accepted.String != "" {
		return inv, ErrInvalid
	}

	ms, err := strconv.ParseInt(expiresAt, 10, 64)
	if err != nil || now.After(time.UnixMilli(ms)) {
		return inv, ErrInvalid
	}
	return inv, nil
}

// Accept turns an invitation into a staff place.
//
// Consuming the token and creating the instructor row happen in ONE
// transaction. Separately, a double-submit creates two instructor rows for
// one person — or consumes the token and then fails, leaving somebody
// invited and unable to accept.
func Accept(db *store.DB, token, userID, userEmail string, now time.Time) error {
	inv, err := Resolve(db, token, now)
	if err != nil {
		return err
	}

	// The invitation names an address; this is the signed-in one. A
	// forwarded link must not make the forwardee staff.
	if !strings.EqualFold(strings.TrimSpace(userEmail), inv.Email) {
		return ErrWrongYou
	}

	return db.Tx(func(tx *sql.Tx) error {
		var tenantID string
		if err := tx.QueryRow(
			"SELECT tenant_id FROM invitations WHERE id = ? AND accepted_at IS NULL", inv.ID,
		).Scan(&tenantID); err != nil {
			// Consumed between Resolve and here.
			return ErrInvalid
		}

		// Somebody taken back on reactivates their existing row; it never
		// inserts a second. Their past lessons point at the original, and
		// instructors_user_id_unique forbids a duplicate anyway.
		res, err := tx.Exec(`
			UPDATE instructors SET deactivated_at = NULL, role = ?
			WHERE tenant_id = ? AND user_id = ?`,
			inv.Role, tenantID, userID)
		if err != nil {
			return err
		}

		if n, _ := res.RowsAffected(); n == 0 {
			// Their own name, not their address. This used to insert the
			// email as the name, so somebody who joined by invitation was
			// called "sam@example.com" on the team list, on the public
			// booking page and in every confirmation email a learner got.
			//
			// Read inside the transaction: the user row exists by now,
			// and it is where the name they typed went.
			name := inv.Email
			var stored string
			if err := tx.QueryRow("SELECT coalesce(name, '') FROM user WHERE id = ?",
				userID).Scan(&stored); err == nil && strings.TrimSpace(stored) != "" {
				name = strings.TrimSpace(stored)
			}

			if _, err := tx.Exec(`
				INSERT INTO instructors (
					id, tenant_id, user_id, name, email, role,
					takes_bookings, hourly_rate
				) VALUES (?, ?, ?, ?, ?, ?, 1, 0)`,
				domain.NewID(), tenantID, userID, name, inv.Email, inv.Role,
			); err != nil {
				return err
			}
		}

		_, err = tx.Exec("UPDATE invitations SET accepted_at = ? WHERE id = ?",
			strconv.FormatInt(now.UnixMilli(), 10), inv.ID)
		return err
	})
}

func randomToken() (string, error) {
	return domain.NewID() + domain.NewID(), nil
}
