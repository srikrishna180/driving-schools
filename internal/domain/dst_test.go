package domain

import (
	"testing"
	"time"
)

// Drive Academy is in Brisbane, which has no daylight saving. Every
// other test in this package therefore runs in a zone where local time
// never jumps, and the suite is pinned to UTC on top of that.
//
// A clone in Melbourne, Sydney, Adelaide, Auckland or London is a
// different app. Twice a year local time skips an hour or repeats one,
// and wall-clock strings — which is how every booking is stored — stop
// mapping one-to-one onto instants. These tests run the time helpers
// across real transitions so a clone in a DST zone is not the thing
// that discovers it.

const melbourne = "Australia/Melbourne"

// Spring forward: 2026-10-04, 02:00 becomes 03:00. 02:30 never happens.
// Autumn back: 2026-04-05, 03:00 becomes 02:00. 02:30 happens twice.

func TestADateStillAdvancesOneDayAcrossATransition(t *testing.T) {
	for _, c := range []struct{ from, want string }{
		{"2026-10-03", "2026-10-04"}, // into spring forward
		{"2026-10-04", "2026-10-05"}, // out of it
		{"2026-04-04", "2026-04-05"}, // into autumn back
		{"2026-04-05", "2026-04-06"}, // out of it
	} {
		if got := AddDays(c.from, 1); got != c.want {
			t.Errorf("AddDays(%s, 1) = %s, want %s — a day was lost to DST",
				c.from, got, c.want)
		}
	}
}

// The weekly template is keyed on weekday. If a transition shifts what
// AddDays thinks the day is, an instructor's Tuesday hours appear on a
// Wednesday for a week.
func TestTheWeekdayIsStableAcrossATransition(t *testing.T) {
	// 2026-10-04 is a Sunday; a week later is also a Sunday.
	for _, date := range []string{"2026-10-03", "2026-10-04", "2026-04-05"} {
		start := DayOfWeek(date)
		week := AddDays(date, 7)
		if got := DayOfWeek(week); got != start {
			t.Errorf("%s is weekday %d but %s (a week later) is %d",
				date, start, week, got)
		}
	}
}

// A booking at a wall-clock time that does not exist. Go resolves the
// gap rather than failing, and whatever it picks must be a real
// instant and must not throw the date backwards.
func TestATimeInsideTheSpringForwardGapStillResolves(t *testing.T) {
	gap := "2026-10-04T02:30"
	got := ToInstant(gap, melbourne)
	if got.IsZero() {
		t.Fatal("a time inside the DST gap produced the zero instant")
	}
	if back := FromInstant(got, melbourne); back[:10] != "2026-10-04" {
		t.Errorf("round-tripping %s gave %s — the date moved", gap, back)
	}
}

// The ambiguous hour in autumn happens twice. Either resolution is
// defensible; silently landing on the previous day is not.
func TestARepeatedHourKeepsItsDate(t *testing.T) {
	doubled := "2026-04-05T02:30"
	got := FromInstant(ToInstant(doubled, melbourne), melbourne)
	if got[:10] != "2026-04-05" {
		t.Errorf("round-tripping the repeated hour gave %s — the date moved", got)
	}
}

// Cancellation fees are charged on hours-until. Across spring forward
// a calendar day is 23 real hours, so "tomorrow" can measure under 24
// and tip a booking into a fee tier the customer was not warned about.
// This records what the app actually does so the behaviour is a
// decision rather than a surprise.
func TestHoursUntilIsMeasuredInRealHoursNotCalendarOnes(t *testing.T) {
	loc := Location(melbourne)
	// Midday the day before the spring-forward Sunday.
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, loc)

	// Same wall-clock time the next day, across the lost hour.
	got := HoursUntil("2026-10-04T12:00", melbourne, now)
	if got < 22 || got > 23.5 {
		t.Errorf("HoursUntil across spring forward = %v; a calendar day there "+
			"is 23 real hours, so anything near 24 means the zone was ignored", got)
	}

	// And the same across autumn back, which is 25.
	now = time.Date(2026, 4, 4, 12, 0, 0, 0, loc)
	got = HoursUntil("2026-04-05T12:00", melbourne, now)
	if got < 24.5 || got > 25.5 {
		t.Errorf("HoursUntil across autumn back = %v, want about 25", got)
	}
}

// Today has to be today in the school's zone, not the server's. A
// droplet runs in UTC; Melbourne is ten or eleven hours ahead, so for
// much of the evening the two disagree about the date — and the
// booking page would open on yesterday.
func TestTodayFollowsTheSchoolNotTheServer(t *testing.T) {
	// 22:00 UTC on 3 October is already 9am on the 4th in Melbourne.
	utcEvening := time.Date(2026, 10, 3, 22, 0, 0, 0, time.UTC)

	if got := TodayIn(melbourne, utcEvening); got != "2026-10-04" {
		t.Errorf("TodayIn(Melbourne) = %s at 22:00 UTC, want 2026-10-04 — "+
			"the booking page would open on the wrong day", got)
	}
	if got := TodayIn("UTC", utcEvening); got != "2026-10-03" {
		t.Errorf("TodayIn(UTC) = %s, want 2026-10-03", got)
	}
}

// A zone name that is not installed must be caught rather than
// silently becoming UTC: a clone configured with a typo would run a
// whole school ten hours out.
func TestAnUnknownZoneIsRejected(t *testing.T) {
	for _, tz := range []string{"Australia/Melbourne", "Europe/London", "UTC"} {
		if !KnownZone(tz) {
			t.Errorf("%s was rejected; a clone could not be deployed there", tz)
		}
	}
	for _, tz := range []string{"Australia/Melbourn", "Mars/Olympus", ""} {
		if KnownZone(tz) {
			t.Errorf("%q was accepted as a timezone", tz)
		}
	}
}

// Several zones a clone could plausibly run in, exercised end to end.
func TestTheClockHoldsUpInEveryPlausibleCloneZone(t *testing.T) {
	for _, tz := range []string{
		"Australia/Brisbane", "Australia/Melbourne", "Australia/Perth",
		"Australia/Adelaide", "Pacific/Auckland", "Europe/London",
		"America/New_York", "UTC",
	} {
		if !KnownZone(tz) {
			t.Errorf("%s is not a known zone", tz)
			continue
		}
		loc := Location(tz)
		now := time.Date(2026, 6, 15, 9, 0, 0, 0, loc)
		today := TodayIn(tz, now)
		if today != "2026-06-15" {
			t.Errorf("%s: TodayIn = %s, want 2026-06-15", tz, today)
		}
		// A booking an hour out must read as an hour out, everywhere.
		h := HoursUntil("2026-06-15T10:00", tz, now)
		if h < 0.9 || h > 1.1 {
			t.Errorf("%s: an hour away measured as %v hours", tz, h)
		}
		if IsPast("2026-06-15T10:00", tz, now) {
			t.Errorf("%s: a future booking was called past", tz)
		}
		if !IsPast("2026-06-15T08:00", tz, now) {
			t.Errorf("%s: a past booking was called future", tz)
		}
	}
}
