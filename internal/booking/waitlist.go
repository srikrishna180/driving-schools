package booking

import (
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// The waiting list: people who wanted a day that was full.
//
// When something frees up they are told, once. A second cancellation the
// same day must not email them again — being told twice about a slot
// somebody else already took is worse than not being told at all.

// WaitlistEntry is somebody waiting for a date.
type WaitlistEntry struct {
	ID         string
	ClientID   string
	ClientName string
	Email      string
	Date       string
}

// JoinWaitlist records interest in a date.
//
// Idempotent on (instructor, client, date): asking twice is the same as
// asking once, and a duplicate would mean two emails.
func JoinWaitlist(db *store.DB, tenantID, instructorID, clientID, date string) error {
	var existing string
	err := db.QueryRow(`
		SELECT id FROM waitlist_entries
		WHERE instructor_id = ? AND client_id = ? AND date = ? AND notified_at IS NULL`,
		instructorID, clientID, date,
	).Scan(&existing)
	if err == nil {
		return nil
	}

	_, err = db.Exec(`
		INSERT INTO waitlist_entries (id, tenant_id, instructor_id, client_id, date)
		VALUES (?, ?, ?, ?, ?)`,
		domain.NewID(), tenantID, instructorID, clientID, date)
	return err
}

// WaitingFor lists people to tell that a date has opened up.
//
// Only those not yet notified. The caller marks them afterwards, so a
// failure to send does not silently consume somebody's one notification.
func WaitingFor(db *store.DB, instructorID, date string) ([]WaitlistEntry, error) {
	rows, err := db.Query(`
		SELECT w.id, w.client_id, c.name, c.email, w.date
		FROM waitlist_entries w JOIN clients c ON c.id = w.client_id
		WHERE w.instructor_id = ? AND w.date = ? AND w.notified_at IS NULL`,
		instructorID, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []WaitlistEntry
	for rows.Next() {
		var e WaitlistEntry
		if err := rows.Scan(&e.ID, &e.ClientID, &e.ClientName, &e.Email, &e.Date); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// MarkNotified records that somebody has been told, so they are not told
// again when the next booking on that date is cancelled.
//
// Written as an ISO 8601 string with milliseconds, which is the shape the
// TypeScript app already stored. Epoch milliseconds would be a different
// type in the same column, and whichever stack read it second would get a
// date in 1970 or a parse error.
func MarkNotified(db *store.DB, entryID string, now time.Time) error {
	_, err := db.Exec(
		"UPDATE waitlist_entries SET notified_at = ? WHERE id = ?",
		now.UTC().Format("2006-01-02T15:04:05.000Z"), entryID)
	return err
}
