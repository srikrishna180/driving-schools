// Package calendar builds the ICS feed a staff member subscribes to.
//
// Built on feeds rather than a provider API on purpose. This app is cloned
// per customer and run by businesses with one to four staff; OAuth would
// mean a Google Cloud project, a consent screen and a verification review
// *per clone*, and would still only cover Google. A feed URL works with
// Google, Apple and Outlook, needs no credentials, and cannot break because
// a token silently expired.
//
// The trade is freshness: subscribers poll on their own schedule and Google
// can take hours. The UI says so rather than implying live sync.
package calendar

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

// SignToken produces the credential in a feed URL.
//
// Matches the TypeScript implementation byte for byte — HMAC-SHA256 over
// "calendar-feed:<id>", base64url without padding — so a URL a staff member
// already pasted into Google keeps working after the port. Re-issuing those
// would mean every member of staff re-subscribing, silently, on the day of
// the deploy.
func SignToken(secret, instructorID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("calendar-feed:" + instructorID))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// TokenValid checks a presented feed token.
//
// Constant time: the token *is* the whole credential, since a calendar app
// cannot log in, so a timing leak here is a leak of the credential itself.
func TokenValid(secret, instructorID, token string) bool {
	return hmac.Equal([]byte(token), []byte(SignToken(secret, instructorID)))
}

// Event is one appointment in the feed.
type Event struct {
	ID        string
	StartTime string // wall clock, "2026-08-27T09:00"
	EndTime   string
	Summary   string
	Location  string
	// Cancelled events are emitted as STATUS:CANCELLED rather than dropped:
	// a calendar that already pulled the event has to be told it is off, and
	// an event that simply disappears from a feed is left sitting in
	// somebody's diary forever.
	Cancelled bool
}

// Build renders events as an ICS document.
//
// Times are written as local wall clock with a TZID, not UTC, because that
// is how they are stored and what they mean: a 9am lesson is 9am in the
// school's zone whatever the subscriber's own calendar is set to.
func Build(calendarName, timezone string, events []Event, now time.Time) string {
	var b strings.Builder

	b.WriteString("BEGIN:VCALENDAR\r\n")
	b.WriteString("VERSION:2.0\r\n")
	b.WriteString("PRODID:-//Drive Academy//Booking//EN\r\n")
	b.WriteString("CALSCALE:GREGORIAN\r\n")
	b.WriteString("METHOD:PUBLISH\r\n")
	b.WriteString(fold("X-WR-CALNAME:" + escape(calendarName)))
	b.WriteString("X-WR-TIMEZONE:" + timezone + "\r\n")

	stamp := now.UTC().Format("20060102T150405Z")

	for _, e := range events {
		b.WriteString("BEGIN:VEVENT\r\n")
		// Stable across regenerations: a changing UID makes every poll look
		// like a new event, so a cancelled lesson would never replace the
		// one already in the diary.
		b.WriteString("UID:" + e.ID + "@drive-academy\r\n")
		b.WriteString("DTSTAMP:" + stamp + "\r\n")
		b.WriteString("DTSTART;TZID=" + timezone + ":" + icsLocal(e.StartTime) + "\r\n")
		b.WriteString("DTEND;TZID=" + timezone + ":" + icsLocal(e.EndTime) + "\r\n")
		b.WriteString(fold("SUMMARY:" + escape(e.Summary)))
		if e.Location != "" {
			// The customer's address, which a phone turns into a navigable
			// destination — the single most useful field for someone
			// driving between jobs.
			b.WriteString(fold("LOCATION:" + escape(e.Location)))
		}
		if e.Cancelled {
			b.WriteString("STATUS:CANCELLED\r\n")
			// Bumping the sequence is what makes a subscriber accept the
			// update rather than keeping the version it already has.
			b.WriteString("SEQUENCE:1\r\n")
		} else {
			b.WriteString("STATUS:CONFIRMED\r\n")
			b.WriteString("SEQUENCE:0\r\n")
		}
		b.WriteString("END:VEVENT\r\n")
	}

	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}

// icsLocal turns "2026-08-27T09:00" into "20260827T090000".
func icsLocal(naive string) string {
	date, clock, ok := strings.Cut(naive, "T")
	if !ok {
		return naive
	}
	return strings.ReplaceAll(date, "-", "") + "T" + strings.ReplaceAll(clock, ":", "") + "00"
}

// escape applies RFC 5545 text escaping.
//
// A comma or a semicolon in a customer's address is a field separator to a
// calendar parser, so an unescaped one silently truncates the location and
// the instructor drives to the wrong half of an address.
func escape(s string) string {
	r := strings.NewReplacer(
		`\`, `\\`,
		`;`, `\;`,
		`,`, `\,`,
		"\n", `\n`,
		"\r", "",
	)
	return r.Replace(s)
}

// fold wraps a line to 75 octets, as RFC 5545 requires.
//
// Google tolerates long lines; Outlook does not, and fails the whole
// calendar rather than the one event.
//
// The limit is in OCTETS but a split must not fall inside a character. A
// customer called "José" in a long address is enough to produce a half
// character, and the result is mojibake in the diary or a rejected feed —
// so the boundary is walked back to the start of the rune it landed in.
func fold(line string) string {
	const limit = 73 // leaves room for CRLF

	if len(line) <= limit {
		return line + "\r\n"
	}

	var b strings.Builder
	cut := safeCut(line, limit)
	b.WriteString(line[:cut])
	b.WriteString("\r\n")

	for rest := line[cut:]; len(rest) > 0; {
		// Continuation lines begin with a space, and are one octet shorter
		// because of it.
		take := safeCut(rest, limit-1)
		b.WriteString(" ")
		b.WriteString(rest[:take])
		b.WriteString("\r\n")
		rest = rest[take:]
	}
	return b.String()
}

// safeCut returns the largest length no greater than max that does not fall
// inside a multi-byte character.
func safeCut(s string, max int) int {
	if len(s) <= max {
		return len(s)
	}
	// Continuation bytes are 10xxxxxx; back up until the next byte starts a
	// character.
	cut := max
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	if cut == 0 {
		// A single character longer than the limit cannot be split at all;
		// emitting it whole beats emitting a broken one.
		return len(s)
	}
	return cut
}

// Summary builds an event title from the pieces a staff member needs to see
// in their own calendar.
func Summary(clientName, serviceName string) string {
	if serviceName == "" {
		return clientName
	}
	return fmt.Sprintf("%s — %s", clientName, serviceName)
}

var _ = domain.DefaultTimezone
