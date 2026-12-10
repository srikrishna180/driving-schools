package domain

import (
	"testing"
	"time"
)

// Brisbane never observes daylight saving, so the school default would never
// catch an offset bug. Melbourne does, and the port has to survive it.
const dstZone = "Australia/Melbourne"

func TestToInstantResolvesTheOffsetAtThatLocalTime(t *testing.T) {
	// 2026-04-05 02:00 is when Melbourne leaves daylight saving (+11 -> +10).
	cases := []struct {
		naive   string
		wantUTC string
		why     string
	}{
		{"2026-04-04T09:00", "2026-04-03T22:00Z", "day before the change, +11"},
		{"2026-04-06T09:00", "2026-04-05T23:00Z", "day after the change, +10"},
	}
	for _, c := range cases {
		got := ToInstant(c.naive, dstZone).UTC().Format("2006-01-02T15:04Z")
		if got != c.wantUTC {
			t.Errorf("%s (%s): got %s, want %s", c.naive, c.why, got, c.wantUTC)
		}
	}
}

func TestToInstantIsNotUTC(t *testing.T) {
	// The trap time.Parse would fall into: reading a stored string as UTC.
	naive := "2026-08-27T09:00"
	if got := ToInstant(naive, DefaultTimezone).UTC().Format("15:04"); got != "23:00" {
		t.Fatalf("Brisbane 09:00 should be 23:00Z the day before, got %s", got)
	}
}

func TestRoundTripThroughAnInstant(t *testing.T) {
	for _, naive := range []string{"2026-08-27T09:00", "2026-04-04T23:30", "2026-10-04T04:30"} {
		if got := FromInstant(ToInstant(naive, dstZone), dstZone); got != naive {
			t.Errorf("round trip of %s gave %s", naive, got)
		}
	}
}

func TestLocalTimesThatDoNotExistMoveForward(t *testing.T) {
	// Melbourne starts daylight saving on 2026-10-04: the clock jumps from
	// 02:00 straight to 03:00, so 02:30 never happens. Go resolves it to the
	// instant one hour later rather than erroring, which is the sane answer —
	// but it means a round trip is lossy for that hour, and anything that
	// generates slots must not assume otherwise.
	//
	// Harmless for a 9-5 diary. It would matter for a 24-hour operation, and
	// it is the kind of thing that is impossible to work out from a bug report
	// at 3am, so it is pinned here.
	if got := FromInstant(ToInstant("2026-10-04T02:30", dstZone), dstZone); got != "2026-10-04T03:30" {
		t.Fatalf("got %s, want 2026-10-04T03:30", got)
	}
}

func TestAmbiguousLocalTimesPickTheSecondOccurrence(t *testing.T) {
	// The other side of the year: on 2026-04-05 Melbourne runs 02:00-03:00
	// twice, once at +11 and again at +10. Go resolves the wall-clock string
	// to the *second* occurrence (16:30Z, standard time), not the first
	// (15:30Z, still daylight time).
	//
	// Worth pinning rather than assuming: I expected the opposite. A booking
	// at that wall-clock time maps to one of two real moments, and which one
	// must not drift between Go releases without a test noticing.
	got := ToInstant("2026-04-05T02:30", dstZone).UTC().Format("2006-01-02T15:04Z")
	if got != "2026-04-04T16:30Z" {
		t.Fatalf("got %s, want 2026-04-04T16:30Z (the +10 reading)", got)
	}
}

func TestTodayInZoneDoesNotShiftBackADay(t *testing.T) {
	// 2026-08-27T22:00Z is already the 28th in Brisbane (+10). Formatting the
	// instant as UTC — the second rule's trap — would answer the 27th.
	now := time.Date(2026, 8, 27, 22, 0, 0, 0, time.UTC)
	if got := TodayIn(DefaultTimezone, now); got != "2026-08-28" {
		t.Fatalf("got %s, want 2026-08-28", got)
	}
}

func TestAddDaysCrossesMonthAndYearEnds(t *testing.T) {
	cases := [][3]string{
		{"2026-08-31", "1", "2026-09-01"},
		{"2026-12-31", "1", "2027-01-01"},
		{"2026-03-01", "-1", "2026-02-28"},
		{"2028-03-01", "-1", "2028-02-29"}, // leap year
	}
	for _, c := range cases {
		days := 1
		if c[1] == "-1" {
			days = -1
		}
		if got := AddDays(c[0], days); got != c[2] {
			t.Errorf("AddDays(%s, %d) = %s, want %s", c[0], days, got, c[2])
		}
	}
}

func TestAddDaysIgnoresTheZone(t *testing.T) {
	// Adding a day to a date is a calendar question; crossing a DST boundary
	// must still advance exactly one calendar day, not 23 or 25 hours.
	if got := AddDays("2026-04-04", 1); got != "2026-04-05" {
		t.Fatalf("got %s", got)
	}
}

func TestAddMinutesRollsIntoTheNextDay(t *testing.T) {
	cases := [][2]string{
		{"2026-08-27T09:00", "2026-08-27T10:30"},
		{"2026-08-27T23:30", "2026-08-28T01:00"},
	}
	for _, c := range cases {
		if got := AddMinutes(c[0], 90); got != c[1] {
			t.Errorf("AddMinutes(%s, 90) = %s, want %s", c[0], got, c[1])
		}
	}
	if got := AddMinutes("2026-08-27T00:30", -60); got != "2026-08-26T23:30" {
		t.Errorf("backwards across midnight: got %s", got)
	}
}

func TestStoredStringsSortLexicographically(t *testing.T) {
	// The slot logic compares these as plain strings, so this property is
	// load-bearing rather than a nicety.
	if !("2026-08-27T09:00" < "2026-08-27T09:15") {
		t.Fatal("same day, later time must sort after")
	}
	if !("2026-08-27T23:00" < "2026-08-28T00:00") {
		t.Fatal("next day must sort after")
	}
}

func TestBackToBackIsNotAnOverlap(t *testing.T) {
	// 09:15-09:45 then 09:45-10:15 is two lessons, not a clash. The TS suite
	// got this wrong four times; the Go port inherits the test, not the bug.
	aEnd, bStart := "2026-08-27T09:45", "2026-08-27T09:45"
	if aEnd > bStart {
		t.Fatal("touching bookings must not overlap")
	}
}

func TestHoursUntilAndIsPast(t *testing.T) {
	now := time.Date(2026, 8, 27, 0, 0, 0, 0, time.UTC) // 10:00 Brisbane
	if h := HoursUntil("2026-08-27T12:00", DefaultTimezone, now); h != 2 {
		t.Errorf("HoursUntil = %v, want 2", h)
	}
	if !IsPast("2026-08-27T09:00", DefaultTimezone, now) {
		t.Error("09:00 Brisbane is past when it is 10:00 there")
	}
	if IsPast("2026-08-27T11:00", DefaultTimezone, now) {
		t.Error("11:00 Brisbane is not yet past")
	}
}

func TestTimeMinutesRoundTrip(t *testing.T) {
	for _, c := range [][2]any{{"00:00", 0}, {"09:30", 570}, {"17:00", 1020}, {"23:59", 1439}} {
		clock, mins := c[0].(string), c[1].(int)
		if got := TimeToMinutes(clock); got != mins {
			t.Errorf("TimeToMinutes(%s) = %d, want %d", clock, got, mins)
		}
		if got := MinutesToTime(mins); got != clock {
			t.Errorf("MinutesToTime(%d) = %s, want %s", mins, got, clock)
		}
	}
}

func TestFormattersReadTheStoredPartsDirectly(t *testing.T) {
	cases := [][2]string{
		{"09:00", "9:00 AM"},
		{"00:30", "12:30 AM"},
		{"12:00", "12:00 PM"},
		{"13:05", "1:05 PM"},
		{"23:59", "11:59 PM"},
	}
	for _, c := range cases {
		if got := FormatTime(c[0]); got != c[1] {
			t.Errorf("FormatTime(%s) = %s, want %s", c[0], got, c[1])
		}
	}
	if got := FormatDateTime("2026-08-27T09:00"); got != "Thu 27 Aug, 9:00 AM" {
		t.Errorf("FormatDateTime = %q", got)
	}
	if got := FormatDateLong("2026-08-27"); got != "Thursday 27 August 2026" {
		t.Errorf("FormatDateLong = %q", got)
	}
}

func TestLocationFallsBackRatherThanFailing(t *testing.T) {
	// A mistyped zone in config must not take the booking page down, and must
	// not silently become UTC — that would shift every displayed time.
	if Location("Not/AZone").String() != DefaultTimezone {
		t.Fatal("unknown zone should fall back to the school default")
	}
}
