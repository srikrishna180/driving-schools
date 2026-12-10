package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// How far either side of today an import reaches. Far enough back that a
// sync after a week away still covers what happened, far enough forward to
// cover the booking window.
const (
	syncBackDays    = 30
	syncForwardDays = 180
)

// SyncResult is what an import managed.
type SyncResult struct {
	Imported int
	// Skipped repeating events the parser does not expand. Surfaced so the
	// screen can admit the import is incomplete rather than implying it is
	// exhaustive.
	SkippedRecurring int
}

// Connect saves a feed address and imports it immediately.
//
// Importing straight away is the point: a staff member who pastes a wrong
// address should find out now, not discover next week that nothing was ever
// blocked.
func Connect(ctx context.Context, db *store.DB, tenantID, instructorID, rawURL string,
	tz string, now time.Time) (SyncResult, error) {

	clean, err := NormaliseURL(rawURL)
	if err != nil {
		return SyncResult{}, err
	}

	// One feed per person. Replacing rather than accumulating means
	// "connect a different calendar" does what it says.
	if _, err := db.Exec(
		"DELETE FROM calendar_feeds WHERE instructor_id = ?", instructorID); err != nil {
		return SyncResult{}, err
	}
	if _, err := db.Exec(`
		INSERT INTO calendar_feeds (id, tenant_id, instructor_id, url, skipped_recurring)
		VALUES (?, ?, ?, ?, 0)`,
		domain.NewID(), tenantID, instructorID, clean); err != nil {
		return SyncResult{}, err
	}

	return Sync(ctx, db, instructorID, tz, now)
}

// Disconnect forgets a feed and frees every slot it was blocking.
func Disconnect(db *store.DB, instructorID string) error {
	if _, err := db.Exec(
		"DELETE FROM external_busy WHERE instructor_id = ?", instructorID); err != nil {
		return err
	}
	_, err := db.Exec("DELETE FROM calendar_feeds WHERE instructor_id = ?", instructorID)
	return err
}

// Sync re-imports a connected feed.
//
// external_busy is REPLACED WHOLESALE rather than merged. An event deleted
// upstream has to free its slot again, and reconciling deletions any other
// way means tracking identifiers that belong to somebody else's calendar
// and are not stable.
func Sync(ctx context.Context, db *store.DB, instructorID, tz string,
	now time.Time) (SyncResult, error) {

	var feedID, tenantID, url string
	err := db.QueryRow(
		"SELECT id, tenant_id, url FROM calendar_feeds WHERE instructor_id = ?", instructorID,
	).Scan(&feedID, &tenantID, &url)

	if errors.Is(err, sql.ErrNoRows) {
		return SyncResult{}, errors.New("no calendar is connected")
	}
	if err != nil {
		return SyncResult{}, err
	}

	body, err := Fetch(ctx, url)
	if err != nil {
		// Recorded so the screen can show why it is stale, instead of
		// displaying a last-synced time that quietly stopped moving.
		db.Exec("UPDATE calendar_feeds SET last_error = ? WHERE id = ?", err.Error(), feedID)
		return SyncResult{}, err
	}

	today := domain.TodayIn(tz, now)
	parsed := ParseBusy(string(body), tz,
		domain.AddDays(today, -syncBackDays), domain.AddDays(today, syncForwardDays))

	err = db.Tx(func(tx *sql.Tx) error {
		// Replace, inside one transaction, so a reader never sees a moment
		// with the old events gone and the new ones not yet written —
		// which would briefly show the whole diary as free.
		if _, err := tx.Exec(
			"DELETE FROM external_busy WHERE instructor_id = ?", instructorID); err != nil {
			return err
		}
		for _, b := range parsed.Busy {
			if _, err := tx.Exec(`
				INSERT INTO external_busy (id, tenant_id, instructor_id, start_time, end_time)
				VALUES (?, ?, ?, ?, ?)`,
				domain.NewID(), tenantID, instructorID, b.StartTime, b.EndTime); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return SyncResult{}, err
	}

	db.Exec(`UPDATE calendar_feeds
	         SET last_synced_at = ?, last_error = NULL, skipped_recurring = ?
	         WHERE id = ?`,
		now.UTC().Format("2006-01-02T15:04:05.000Z"), parsed.SkippedRecurring, feedID)

	return SyncResult{Imported: len(parsed.Busy), SkippedRecurring: parsed.SkippedRecurring}, nil
}
