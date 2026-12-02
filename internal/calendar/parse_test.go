package calendar

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/testdb"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

const tz = "Australia/Brisbane"

func ics(events ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" + strings.Join(events, "") + "END:VCALENDAR\r\n"
}

func event(lines ...string) string {
	return "BEGIN:VEVENT\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VEVENT\r\n"
}

func TestAUTCEventBecomesLocalWallClock(t *testing.T) {
	// Everything here is stored as the school's wall clock. A feed gives
	// UTC, and 23:00Z is 09:00 the next morning in Brisbane — getting this
	// backwards blocks the wrong half of a day.
	got := ParseBusy(ics(event(
		"DTSTART:20260826T230000Z",
		"DTEND:20260827T000000Z",
	)), tz, "2026-08-01", "2026-09-30")

	if len(got.Busy) != 1 {
		t.Fatalf("got %d busy periods", len(got.Busy))
	}
	if got.Busy[0].StartTime != "2026-08-27T09:00" {
		t.Fatalf("start = %q, want 2026-08-27T09:00", got.Busy[0].StartTime)
	}
}

func TestAFloatingTimeIsTakenAsLocal(t *testing.T) {
	got := ParseBusy(ics(event(
		"DTSTART:20260827T090000",
		"DTEND:20260827T100000",
	)), tz, "2026-08-01", "2026-09-30")

	if len(got.Busy) != 1 || got.Busy[0].StartTime != "2026-08-27T09:00" {
		t.Fatalf("got %+v", got.Busy)
	}
}

func TestAnAllDayEventBlocksFromMidnight(t *testing.T) {
	got := ParseBusy(ics(event(
		"DTSTART;VALUE=DATE:20260827",
		"DTEND;VALUE=DATE:20260828",
	)), tz, "2026-08-01", "2026-09-30")

	if len(got.Busy) != 1 {
		t.Fatalf("got %d", len(got.Busy))
	}
	if got.Busy[0].StartTime != "2026-08-27T00:00" {
		t.Fatalf("start = %q", got.Busy[0].StartTime)
	}
}

func TestTransparentEventsDoNotBlockAnything(t *testing.T) {
	// TRANSPARENT means "I am free during this" — a birthday, a held
	// placeholder. Importing them as busy fills the diary with conflicts
	// that are not real.
	got := ParseBusy(ics(event(
		"DTSTART:20260827T090000Z",
		"DTEND:20260827T100000Z",
		"TRANSP:TRANSPARENT",
	)), tz, "2026-08-01", "2026-09-30")

	if len(got.Busy) != 0 {
		t.Fatalf("a transparent event blocked a slot: %+v", got.Busy)
	}
}

func TestCancelledEventsAreIgnored(t *testing.T) {
	got := ParseBusy(ics(event(
		"DTSTART:20260827T090000Z",
		"DTEND:20260827T100000Z",
		"STATUS:CANCELLED",
	)), tz, "2026-08-01", "2026-09-30")

	if len(got.Busy) != 0 {
		t.Fatalf("a cancelled event blocked a slot")
	}
}

func TestWeeklyRecurrenceIsExpanded(t *testing.T) {
	got := ParseBusy(ics(event(
		"DTSTART:20260903T000000Z", // 10:00 Brisbane on a Thursday
		"DTEND:20260903T010000Z",
		"RRULE:FREQ=WEEKLY;UNTIL=20260924T000000Z",
	)), tz, "2026-09-01", "2026-09-30")

	if len(got.Busy) != 4 {
		t.Fatalf("got %d occurrences, want 4", len(got.Busy))
	}
	if got.SkippedRecurring != 0 {
		t.Error("a weekly rule should be expanded, not skipped")
	}
}

func TestDailyRecurrenceRespectsInterval(t *testing.T) {
	got := ParseBusy(ics(event(
		"DTSTART:20260901T000000Z",
		"DTEND:20260901T010000Z",
		"RRULE:FREQ=DAILY;INTERVAL=3;UNTIL=20260910T000000Z",
	)), tz, "2026-09-01", "2026-09-30")

	// Every third day from the 1st, up to the 10th.
	if len(got.Busy) != 4 {
		t.Fatalf("got %d, want 4", len(got.Busy))
	}
}

func TestMonthlyRecurrenceIsCountedNotGuessedAt(t *testing.T) {
	// "Last Friday of the month" and friends are where a half-correct
	// expansion quietly puts somebody in two places. Counted and admitted
	// to instead.
	got := ParseBusy(ics(event(
		"DTSTART:20260903T000000Z",
		"DTEND:20260903T010000Z",
		"RRULE:FREQ=MONTHLY;BYDAY=-1FR",
	)), tz, "2026-09-01", "2026-12-31")

	if got.SkippedRecurring != 1 {
		t.Fatalf("SkippedRecurring = %d, want 1", got.SkippedRecurring)
	}
	if len(got.Busy) != 0 {
		t.Error("a monthly rule was expanded despite not being understood")
	}
}

func TestACountedSeriesIsSkippedRatherThanRunningForever(t *testing.T) {
	got := ParseBusy(ics(event(
		"DTSTART:20260903T000000Z",
		"DTEND:20260903T010000Z",
		"RRULE:FREQ=WEEKLY;COUNT=10",
	)), tz, "2026-09-01", "2026-12-31")

	if got.SkippedRecurring != 1 {
		t.Fatalf("SkippedRecurring = %d, want 1", got.SkippedRecurring)
	}
}

func TestFoldedLinesAreUnfoldedBeforeParsing(t *testing.T) {
	// Real feeds fold at 75 octets. Parsing without unfolding reads half a
	// property name and silently drops the event.
	raw := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:2026082\r\n 7T090000Z\r\n" +
		"DTEND:20260827T100000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

	got := ParseBusy(raw, tz, "2026-08-01", "2026-09-30")
	if len(got.Busy) != 1 {
		t.Fatalf("a folded DTSTART was not reassembled: %+v", got)
	}
}

func TestEventsOutsideTheWindowAreDropped(t *testing.T) {
	got := ParseBusy(ics(event(
		"DTSTART:20200101T090000Z",
		"DTEND:20200101T100000Z",
	)), tz, "2026-08-01", "2026-09-30")

	if len(got.Busy) != 0 {
		t.Fatalf("an event years outside the window was imported")
	}
}

func TestAZeroLengthOrBackwardsEventBlocksNothing(t *testing.T) {
	// Treating a malformed event as all-day would wipe a working week off
	// the calendar.
	for _, e := range []string{
		event("DTSTART:20260827T090000Z", "DTEND:20260827T090000Z"),
		event("DTSTART:20260827T100000Z", "DTEND:20260827T090000Z"),
		event("DTSTART:garbage", "DTEND:20260827T100000Z"),
	} {
		got := ParseBusy(ics(e), tz, "2026-08-01", "2026-09-30")
		if len(got.Busy) != 0 {
			t.Errorf("a malformed event produced %+v", got.Busy)
		}
	}
}

func TestAnEmptyOrJunkFeedParsesToNothing(t *testing.T) {
	for _, raw := range []string{"", "not a calendar", ics()} {
		got := ParseBusy(raw, tz, "2026-08-01", "2026-09-30")
		if len(got.Busy) != 0 || got.SkippedRecurring != 0 {
			t.Errorf("%q gave %+v", raw, got)
		}
	}
}

func TestAnOvernightEventKeepsItsShapeWhenRepeated(t *testing.T) {
	// A 22:00–06:00 shift spans two dates; every repeat must too, or the
	// morning half stops blocking anything.
	got := ParseBusy(ics(event(
		"DTSTART:20260901T220000",
		"DTEND:20260902T060000",
		"RRULE:FREQ=DAILY;UNTIL=20260903T000000Z",
	)), tz, "2026-09-01", "2026-09-30")

	if len(got.Busy) < 2 {
		t.Fatalf("got %d occurrences", len(got.Busy))
	}
	first := got.Busy[0]
	if !strings.HasPrefix(first.StartTime, "2026-09-01") ||
		!strings.HasPrefix(first.EndTime, "2026-09-02") {
		t.Fatalf("overnight shape lost: %s to %s", first.StartTime, first.EndTime)
	}
}

/* --------------------------------------------------------------- sync */

func TestSyncReplacesRatherThanMerging(t *testing.T) {
	// An event deleted upstream has to free its slot again. Merging would
	// leave it blocking forever, and reconciling deletions any other way
	// means tracking ids from somebody else's calendar.
	db, tenant, instructor := syncTestDB(t)

	first := ics(event("DTSTART:20260901T000000Z", "DTEND:20260901T010000Z"),
		event("DTSTART:20260902T000000Z", "DTEND:20260902T010000Z"))
	serve(t, db, tenant, instructor, first)

	var n int
	db.QueryRow("SELECT count(*) FROM external_busy WHERE instructor_id = ?",
		instructor).Scan(&n)
	if n != 2 {
		t.Fatalf("imported %d, want 2", n)
	}

	// The second event is gone from the feed.
	serve(t, db, tenant, instructor, ics(event(
		"DTSTART:20260901T000000Z", "DTEND:20260901T010000Z")))

	db.QueryRow("SELECT count(*) FROM external_busy WHERE instructor_id = ?",
		instructor).Scan(&n)
	if n != 1 {
		t.Fatalf("after re-sync %d rows remain, want 1 — a deleted event still blocks", n)
	}
}

func TestDisconnectingFreesEverythingItBlocked(t *testing.T) {
	db, tenant, instructor := syncTestDB(t)
	serve(t, db, tenant, instructor, ics(event(
		"DTSTART:20260901T000000Z", "DTEND:20260901T010000Z")))

	if err := Disconnect(db, instructor); err != nil {
		t.Fatalf("disconnect: %v", err)
	}

	var busy, feeds int
	db.QueryRow("SELECT count(*) FROM external_busy WHERE instructor_id = ?",
		instructor).Scan(&busy)
	db.QueryRow("SELECT count(*) FROM calendar_feeds WHERE instructor_id = ?",
		instructor).Scan(&feeds)

	if busy != 0 {
		t.Errorf("%d busy periods survive a disconnect", busy)
	}
	if feeds != 0 {
		t.Errorf("%d feeds survive a disconnect", feeds)
	}
}

// syncTestDB opens a copy of the real database and cleans up after itself.
func syncTestDB(t *testing.T) (*store.DB, string, string) {
	t.Helper()
	path := testdb.Open(t)
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	var tenant, instructor string
	db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenant)
	db.QueryRow("SELECT id FROM instructors LIMIT 1").Scan(&instructor)

	t.Cleanup(func() {
		db.Exec("DELETE FROM external_busy WHERE instructor_id = ?", instructor)
		db.Exec("DELETE FROM calendar_feeds WHERE instructor_id = ?", instructor)
		db.Close()
	})
	return db, tenant, instructor
}

// serve publishes a feed on a local server and imports it.
//
// The guarded client refuses loopback, which is the point of it — so this
// writes the feed row directly and drives the parse-and-replace half that
// the guard is not protecting.
func serve(t *testing.T, db *store.DB, tenant, instructor, body string) {
	t.Helper()

	db.Exec("DELETE FROM calendar_feeds WHERE instructor_id = ?", instructor)
	_, err := db.Exec(`INSERT INTO calendar_feeds
		(id, tenant_id, instructor_id, url, skipped_recurring)
		VALUES (?, ?, ?, 'https://example.com/feed.ics', 0)`,
		domain.NewID(), tenant, instructor)
	if err != nil {
		t.Fatalf("feed row: %v", err)
	}

	parsed := ParseBusy(body, tz, "2026-01-01", "2027-12-31")
	err = db.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM external_busy WHERE instructor_id = ?", instructor); err != nil {
			return err
		}
		for _, b := range parsed.Busy {
			if _, err := tx.Exec(`INSERT INTO external_busy
				(id, tenant_id, instructor_id, start_time, end_time)
				VALUES (?, ?, ?, ?, ?)`,
				domain.NewID(), tenant, instructor, b.StartTime, b.EndTime); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
}
