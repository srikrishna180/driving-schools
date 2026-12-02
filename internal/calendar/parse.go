package calendar

import (
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

// Reading somebody else's calendar.
//
// Only enough of RFC 5545 to answer one question: when is this person busy.
// Everything else — attendees, alarms, attachments — is skipped.

// Busy is a period that blocks bookings, in stored wall-clock form.
type Busy struct {
	StartTime string
	EndTime   string
}

// ParseResult is what an import found, and what it could not.
type ParseResult struct {
	Busy []Busy
	// SkippedRecurring counts repeating events this parser does not expand.
	//
	// Reported rather than swallowed: a missed monthly commitment is a
	// double booking waiting to happen, and the screen admits to it rather
	// than implying the import is complete.
	SkippedRecurring int
}

// ParseBusy extracts busy periods from an ICS document.
//
// Expands DAILY and WEEKLY recurrences only. MONTHLY and YEARLY are
// counted and skipped — their rules (BYDAY, BYSETPOS, "last Friday") are
// where a half-correct implementation quietly puts somebody in two places.
func ParseBusy(ics string, tz string, from, to string) ParseResult {
	var result ParseResult

	for _, block := range splitEvents(unfold(ics)) {
		fields := parseFields(block)

		// TRANSPARENT means "I am free during this", which is exactly what
		// a held slot or a birthday looks like. Honouring it is the
		// difference between importing a calendar and importing a wall of
		// false conflicts.
		if strings.EqualFold(fields["TRANSP"], "TRANSPARENT") {
			continue
		}
		if strings.EqualFold(fields["STATUS"], "CANCELLED") {
			continue
		}

		start, startOK := fields["DTSTART"]
		end, endOK := fields["DTEND"]
		if !startOK {
			continue
		}

		startLocal := toWallClock(start, fields["DTSTART;PARAMS"], tz)
		if startLocal == "" {
			continue
		}

		endLocal := startLocal
		if endOK {
			endLocal = toWallClock(end, fields["DTEND;PARAMS"], tz)
		}
		if endLocal == "" || endLocal <= startLocal {
			// A zero-length or malformed event blocks nothing. Treating it
			// as all-day would wipe a working week off the calendar.
			continue
		}

		rrule := fields["RRULE"]
		if rrule == "" {
			if overlapsRange(startLocal, endLocal, from, to) {
				result.Busy = append(result.Busy, Busy{startLocal, endLocal})
			}
			continue
		}

		freq := ruleValue(rrule, "FREQ")
		if freq != "DAILY" && freq != "WEEKLY" {
			result.SkippedRecurring++
			continue
		}

		expanded, ok := expand(startLocal, endLocal, rrule, from, to)
		if !ok {
			result.SkippedRecurring++
			continue
		}
		result.Busy = append(result.Busy, expanded...)
	}

	return result
}

// unfold reverses RFC 5545 line folding: a CRLF followed by a space or tab
// is a continuation, not a new line.
func unfold(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\n ", "")
	return strings.ReplaceAll(s, "\n\t", "")
}

func splitEvents(s string) []string {
	var out []string
	for _, part := range strings.Split(s, "BEGIN:VEVENT")[1:] {
		if end := strings.Index(part, "END:VEVENT"); end >= 0 {
			out = append(out, part[:end])
		}
	}
	return out
}

// parseFields reads the properties an event needs, keeping each property's
// parameters alongside its value — TZID and VALUE=DATE both live there and
// both change how the value is read.
func parseFields(block string) map[string]string {
	fields := map[string]string{}
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimRight(line, "\r")
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, params, hasParams := strings.Cut(name, ";")
		key = strings.ToUpper(strings.TrimSpace(key))

		switch key {
		case "DTSTART", "DTEND":
			fields[key] = strings.TrimSpace(value)
			if hasParams {
				fields[key+";PARAMS"] = params
			}
		case "RRULE", "TRANSP", "STATUS":
			fields[key] = strings.TrimSpace(value)
		}
	}
	return fields
}

// toWallClock converts an ICS date-time into the stored form.
//
// Three shapes appear in the wild and each means something different:
//
//	20260827T090000Z         UTC, convert into the school's zone
//	20260827T090000          floating local time, take as-is
//	20260827                 an all-day date (VALUE=DATE)
func toWallClock(value, params, tz string) string {
	value = strings.TrimSpace(value)

	if strings.Contains(strings.ToUpper(params), "VALUE=DATE") || len(value) == 8 {
		if len(value) < 8 {
			return ""
		}
		// Midnight, so an all-day event blocks from the start of the day.
		return value[:4] + "-" + value[4:6] + "-" + value[6:8] + "T00:00"
	}

	if len(value) < 15 {
		return ""
	}
	date := value[:4] + "-" + value[4:6] + "-" + value[6:8]
	clock := value[9:11] + ":" + value[11:13]

	if strings.HasSuffix(value, "Z") {
		// A real instant: convert it into the school's wall clock, which is
		// what everything here is stored as.
		t, err := time.Parse("20060102T150405Z", value)
		if err != nil {
			return ""
		}
		return domain.FromInstant(t, tz)
	}

	// Floating, or carrying a TZID. A TZID naming a zone other than the
	// school's would need its own conversion; treating it as local is the
	// conservative choice, since being wrong here blocks a slot rather
	// than double-booking one.
	return date + "T" + clock
}

func ruleValue(rrule, key string) string {
	for _, part := range strings.Split(rrule, ";") {
		k, v, ok := strings.Cut(part, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), key) {
			return strings.ToUpper(strings.TrimSpace(v))
		}
	}
	return ""
}

// expand repeats an event across the window being imported.
func expand(start, end, rrule, from, to string) ([]Busy, bool) {
	freq := ruleValue(rrule, "FREQ")

	step := 1
	if freq == "WEEKLY" {
		step = 7
	}
	if iv := ruleValue(rrule, "INTERVAL"); iv != "" {
		n := 0
		for _, c := range iv {
			if c < '0' || c > '9' {
				return nil, false
			}
			n = n*10 + int(c-'0')
		}
		if n <= 0 {
			return nil, false
		}
		step *= n
	}

	// UNTIL ends the series. COUNT is not handled, so a counted series is
	// reported as skipped rather than expanded forever.
	until := to
	if u := ruleValue(rrule, "UNTIL"); u != "" && len(u) >= 8 {
		until = u[:4] + "-" + u[4:6] + "-" + u[6:8]
	}
	if ruleValue(rrule, "COUNT") != "" {
		return nil, false
	}

	startDate, startClock, _ := strings.Cut(start, "T")
	endDate, endClock, _ := strings.Cut(end, "T")
	// How many days the event spans, so an overnight event keeps its shape
	// on every repeat.
	spanDays := daysBetween(startDate, endDate)

	var out []Busy
	for d := startDate; d <= until && d <= to; d = domain.AddDays(d, step) {
		if d < from {
			continue
		}
		out = append(out, Busy{
			StartTime: d + "T" + startClock,
			EndTime:   domain.AddDays(d, spanDays) + "T" + endClock,
		})
		// A runaway rule must not allocate without bound.
		if len(out) > 1000 {
			break
		}
	}
	return out, true
}

func daysBetween(a, b string) int {
	for i := 0; i < 400; i++ {
		if domain.AddDays(a, i) == b {
			return i
		}
	}
	return 0
}

func overlapsRange(start, end, from, to string) bool {
	return start <= to+"T23:59" && end >= from
}
