// Package domain holds the rules of the business, with no knowledge of HTTP,
// templates or SQL. It is the part that a handler calls and a test exercises
// directly.
package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Time handling.
//
// Every time we store is WALL-CLOCK TIME IN THE SCHOOL'S TIMEZONE:
//
//	dates      "YYYY-MM-DD"        e.g. "2026-08-27"
//	date-times "YYYY-MM-DDTHH:MM"  e.g. "2026-08-27T09:00"
//
// That is the right model for a booking app: an instructor works 9am-5pm
// local, and "does 9:00 overlap 9:30" is a wall-clock question. It also means
// these strings sort and compare lexicographically, which the slot logic
// relies on — and it is why they stay strings here rather than becoming
// time.Time. The database holds exactly these strings and is shared with the
// TypeScript app during the port, so the two must agree byte for byte.
//
// The original rules were "never construct a Date from a naive string" and
// "never call toISOString to get a date back". Go has the same traps in
// different clothes:
//
//  1. NEVER time.Parse on a stored string. It assumes UTC, so every
//     comparison against now is wrong by the zone offset. Use ToInstant,
//     which parses *in* the school's location.
//
//  2. NEVER .UTC() or .Format on an instant to recover a stored date. Under
//     +10 local midnight is the previous UTC day and every date shifts back
//     one. Use AddDays / TodayIn, which work on the wall-clock string.
//
// Display needs no conversion at all — the stored string already *is* the
// school's wall clock, so the formatters read its parts directly.

// DefaultTimezone is the school's zone. Per-customer config overrides it.
const DefaultTimezone = "Australia/Brisbane"

// Layouts for the two stored shapes.
const (
	layoutDate     = "2006-01-02"
	layoutDateTime = "2006-01-02T15:04"
)

var (
	monthsShort = [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	monthsLong  = [...]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	daysShort   = [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	daysLong    = [...]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
)

// Location resolves a zone name, falling back to the school default rather
// than failing a request: a mistyped zone in config should not take the
// booking page down, and UTC would silently shift every displayed time.
func Location(tz string) *time.Location {
	if tz == "" {
		tz = DefaultTimezone
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		if loc, err = time.LoadLocation(DefaultTimezone); err == nil {
			return loc
		}
		return time.UTC
	}
	return loc
}

// DayOfWeek returns 0 for Sunday through 6 for Saturday, matching the
// day_of_week column that availability templates are keyed by.
func DayOfWeek(date string) int {
	t, err := time.Parse(layoutDate, date)
	if err != nil {
		return 0
	}
	// Parsed as UTC deliberately: this asks which named day the calendar date
	// falls on, which no timezone can change.
	return int(t.Weekday())
}

// AddDays moves a "YYYY-MM-DD" string by whole days, staying in wall-clock
// terms. Month and year ends are the calendar's problem, not ours.
func AddDays(date string, days int) string {
	t, err := time.Parse(layoutDate, date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format(layoutDate)
}

// TimeToMinutes converts "09:30" to 570.
func TimeToMinutes(t string) int {
	parts := strings.SplitN(t, ":", 2)
	if len(parts) != 2 {
		return 0
	}
	h, _ := strconv.Atoi(parts[0])
	m, _ := strconv.Atoi(parts[1])
	return h*60 + m
}

// MinutesToTime converts 570 to "09:30". Values past midnight wrap, which is
// what a working window running to 24:00 needs.
func MinutesToTime(mins int) string {
	mins = ((mins % 1440) + 1440) % 1440
	return fmt.Sprintf("%02d:%02d", mins/60, mins%60)
}

// AddMinutes shifts a stored date-time, rolling into the next day when a
// booking crosses midnight.
func AddMinutes(naive string, minutes int) string {
	date, clock, ok := strings.Cut(naive, "T")
	if !ok {
		return naive
	}
	total := TimeToMinutes(clock) + minutes
	dayShift := total / 1440
	if total < 0 && total%1440 != 0 {
		dayShift--
	}
	return AddDays(date, dayShift) + "T" + MinutesToTime(total)
}

// ToInstant turns a stored wall-clock string into the real instant it refers
// to in the school's zone.
//
// ParseInLocation is the whole point: it resolves the offset *at that local
// time*, so it lands correctly on either side of a daylight-saving change.
// time.Parse would read the same string as UTC and be wrong by the offset
// every time.
func ToInstant(naive, tz string) time.Time {
	layout := layoutDateTime
	if len(naive) == len(layoutDate) {
		layout = layoutDate
	}
	t, err := time.ParseInLocation(layout, naive, Location(tz))
	if err != nil {
		return time.Time{}
	}
	return t
}

// FromInstant is the inverse: a real instant rendered as the wall-clock
// string it corresponds to in a zone. Needed whenever a time arrives from
// outside — a calendar feed gives UTC, and everything here is local.
func FromInstant(instant time.Time, tz string) string {
	return instant.In(Location(tz)).Format(layoutDateTime)
}

// TodayIn is the current wall-clock date in the school's zone.
func TodayIn(tz string, now time.Time) string {
	return now.In(Location(tz)).Format(layoutDate)
}

// HoursUntil is the hours from now until a stored time. Negative if past.
func HoursUntil(naive, tz string, now time.Time) float64 {
	return ToInstant(naive, tz).Sub(now).Hours()
}

// IsPast reports whether a stored time has already happened.
func IsPast(naive, tz string, now time.Time) bool {
	return !ToInstant(naive, tz).After(now)
}

/* ------------------------------------------------------------------ *
 * Display — reads the stored parts directly, no conversion anywhere
 * ------------------------------------------------------------------ */

// FormatTime renders "09:00" as "9:00 AM".
func FormatTime(clock string) string {
	mins := TimeToMinutes(clock)
	h, m := mins/60, mins%60
	suffix := "AM"
	if h >= 12 {
		suffix = "PM"
	}
	switch {
	case h == 0:
		h = 12
	case h > 12:
		h -= 12
	}
	return fmt.Sprintf("%d:%02d %s", h, m, suffix)
}

// FormatDate renders "2026-08-27" as "Thu 27 Aug 2026".
func FormatDate(date string) string {
	t, err := time.Parse(layoutDate, date)
	if err != nil {
		return date
	}
	return fmt.Sprintf("%s %d %s %d",
		daysShort[int(t.Weekday())], t.Day(), monthsShort[int(t.Month())-1], t.Year())
}

// FormatDateLong renders "2026-08-27" as "Thursday 27 August 2026".
func FormatDateLong(date string) string {
	t, err := time.Parse(layoutDate, date)
	if err != nil {
		return date
	}
	return fmt.Sprintf("%s %d %s %d",
		daysLong[int(t.Weekday())], t.Day(), monthsLong[int(t.Month())-1], t.Year())
}

// FormatDateTime renders "2026-08-27T09:00" as "Thu 27 Aug, 9:00 AM".
func FormatDateTime(naive string) string {
	date, clock, ok := strings.Cut(naive, "T")
	if !ok {
		return naive
	}
	t, err := time.Parse(layoutDate, date)
	if err != nil {
		return naive
	}
	return fmt.Sprintf("%s %d %s, %s",
		daysShort[int(t.Weekday())], t.Day(), monthsShort[int(t.Month())-1], FormatTime(clock))
}

// FormatDateTimeLong renders "2026-08-27T09:00" as
// "Thursday 27 August 2026 at 9:00 AM".
func FormatDateTimeLong(naive string) string {
	date, clock, ok := strings.Cut(naive, "T")
	if !ok {
		return naive
	}
	return FormatDateLong(date) + " at " + FormatTime(clock)
}

// MinutesBetween is how long a booking runs, from its stored start and end.
//
// Derived rather than stored: a booking's length is the difference between
// two wall-clock strings, and keeping a third field in step with them is a
// way to end up with a 60-minute lesson that ends 90 minutes later. Both
// strings are in the school's zone, so this is plain arithmetic — no Date,
// no zone conversion, and correct across a DST boundary because the stored
// wall-clock times are what the instructor's day actually looked like.
func MinutesBetween(start, end string) int {
	_, startClock, ok := strings.Cut(start, "T")
	if !ok {
		return 0
	}
	endDate, endClock, ok := strings.Cut(end, "T")
	if !ok {
		return 0
	}
	startDate, _, _ := strings.Cut(start, "T")

	mins := TimeToMinutes(endClock) - TimeToMinutes(startClock)

	// A booking that runs past midnight ends on a later date. Plain
	// calendar arithmetic on the date halves — no zone is involved, so
	// there is nothing here for DST to shift.
	if endDate != startDate {
		a, errA := time.Parse("2006-01-02", startDate)
		b, errB := time.Parse("2006-01-02", endDate)
		if errA == nil && errB == nil {
			mins += 1440 * int(b.Sub(a).Hours()/24)
		}
	}
	return mins
}

// KnownZone reports whether this machine can resolve a zone name.
//
// Location deliberately falls back rather than failing, which is right for
// rendering a page and wrong for accepting a setting: saving a zone the
// server cannot resolve would silently shift every displayed time by hours
// and look like a scheduling bug months later. Validate before you store.
func KnownZone(tz string) bool {
	if strings.TrimSpace(tz) == "" {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

// FromSQLStamp renders a database timestamp — the "2006-01-02 15:04:05"
// UTC form that better-auth and the audit log write — as a wall-clock
// string in a zone.
//
// These are genuine instants, unlike the naive booking times, so they are
// rightly stored in UTC. Displaying them is where it goes wrong: slicing
// the date off the stored string shows the UTC day, so under AEST (+10)
// everything logged between midnight and 10am is reported as having
// happened the day before. An audit trail that misdates the morning is
// worse than no audit trail, because it is believed.
//
// An unparseable value is returned unchanged rather than guessed at.
func FromSQLStamp(stamp, tz string) string {
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02 15:04:05.999999999-07:00",
	} {
		if t, err := time.ParseInLocation(layout, stamp, time.UTC); err == nil {
			return FromInstant(t, tz)
		}
	}
	return stamp
}

// TimeChoice is one option in a time picker: the stored value and what a
// person reads.
type TimeChoice struct {
	Value string // "09:15"
	Label string // "9:15 AM"
}

// TimeChoices lists every quarter hour from 05:00 to 22:00.
//
// The browser's own <input type="time"> is what this replaces. On a screen
// with twenty-eight of them it is a wall of "--:-- --" placeholders, spin
// buttons and clock glyphs that differ between Chrome, Safari and Firefox,
// and nothing can be styled. A working day is also not an arbitrary
// instant: nobody starts at 09:07, so a list is both tidier and fewer
// keystrokes than typing one.
//
// Quarter hours because a half-hour grid cannot express a 45-minute lesson
// starting at 09:15, and a five-minute grid is 205 options to scroll.
func TimeChoices() []TimeChoice {
	const (
		first = 5 * 60
		last  = 22 * 60
		step  = 15
	)
	out := make([]TimeChoice, 0, (last-first)/step+1)
	for m := first; m <= last; m += step {
		v := fmt.Sprintf("%02d:%02d", m/60, m%60)
		out = append(out, TimeChoice{Value: v, Label: FormatTime(v)})
	}
	return out
}
