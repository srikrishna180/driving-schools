package calendar

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var fixedNow = time.Date(2026, 8, 20, 3, 4, 5, 0, time.UTC)

func sample() []Event {
	return []Event{{
		ID:        "bk1",
		StartTime: "2026-08-27T09:00",
		EndTime:   "2026-08-27T10:00",
		Summary:   "Jordan Reilly — 1 hour lesson",
		Location:  "12 Example St, Brisbane",
	}}
}

func TestTheTokenMatchesWhatTheTypeScriptAppIssued(t *testing.T) {
	// Staff have already pasted these URLs into Google and Apple. A
	// different token means every one of them silently stops updating on
	// the day of the deploy, with no error anywhere.
	//
	const (
		secret = "test-secret"
		id     = "instructor-1"
		// Produced by the TypeScript implementation:
		//   createHmac("sha256", secret)
		//     .update(`calendar-feed:${id}`).digest("base64url")
		// Pinned as a literal so this is a cross-implementation check and
		// not merely Go agreeing with itself.
		fromTypeScript = "DIBCYmHQGPE453KyKr1aJAyo-jtmTZ48J6-LuJENwIM"
	)
	got := SignToken(secret, id)

	if got != fromTypeScript {
		t.Fatalf("token = %q, want %q — every existing staff subscription would stop updating",
			got, fromTypeScript)
	}

	if strings.ContainsAny(got, "+/=") {
		t.Errorf("token %q is not base64url without padding", got)
	}
	if !TokenValid(secret, id, got) {
		t.Fatal("our own token failed to verify")
	}
	if TokenValid(secret, id, got+"x") {
		t.Fatal("a tampered token verified")
	}
	if TokenValid("another-secret", id, got) {
		t.Fatal("a token signed with another secret verified")
	}
	if TokenValid(secret, "instructor-2", got) {
		t.Fatal("one instructor's token works for another's calendar")
	}
}

func TestTheDocumentHasTheEnvelopeCalendarsExpect(t *testing.T) {
	ics := Build("Drive Academy", "Australia/Brisbane", sample(), fixedNow)

	for _, want := range []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "CALSCALE:GREGORIAN",
		"BEGIN:VEVENT", "END:VEVENT", "END:VCALENDAR",
	} {
		if !strings.Contains(ics, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestLinesEndWithCRLF(t *testing.T) {
	// RFC 5545 requires it, and Outlook enforces it — a feed with bare
	// newlines fails to import as a whole rather than per event.
	ics := Build("Drive Academy", "Australia/Brisbane", sample(), fixedNow)
	for _, line := range strings.Split(ics, "\r\n") {
		if strings.Contains(line, "\n") {
			t.Fatalf("a line ends with a bare newline: %q", line)
		}
	}
}

func TestTimesAreLocalWallClockWithAZone(t *testing.T) {
	// Not UTC: a 9am lesson is 9am in the school's zone, whatever the
	// subscriber's own calendar is set to. Converting would make the event
	// drift for anyone travelling.
	ics := Build("Drive Academy", "Australia/Brisbane", sample(), fixedNow)

	if !strings.Contains(ics, "DTSTART;TZID=Australia/Brisbane:20260827T090000") {
		t.Error("DTSTART is not local wall clock with a TZID")
	}
	if !strings.Contains(ics, "DTEND;TZID=Australia/Brisbane:20260827T100000") {
		t.Error("DTEND is wrong")
	}
	if strings.Contains(ics, "DTSTART:20260826T230000Z") {
		t.Error("the time was converted to UTC")
	}
}

func TestACancelledEventIsMarkedNotDropped(t *testing.T) {
	// A calendar that already pulled the event has to be told it is off. An
	// event that simply vanishes from the feed sits in the diary forever.
	events := sample()
	events[0].Cancelled = true
	ics := Build("Drive Academy", "Australia/Brisbane", events, fixedNow)

	if !strings.Contains(ics, "STATUS:CANCELLED") {
		t.Error("a cancelled booking must be published as cancelled")
	}
	if !strings.Contains(ics, "UID:bk1@drive-academy") {
		t.Error("the cancellation must carry the same UID as the original")
	}
	// Without a higher sequence a subscriber keeps the version it has.
	if !strings.Contains(ics, "SEQUENCE:1") {
		t.Error("a cancellation needs a bumped SEQUENCE to be accepted")
	}
}

func TestUIDsAreStableAcrossRegenerations(t *testing.T) {
	// A changing UID makes every poll look like a brand new event, so the
	// diary fills with duplicates and a cancellation never matches.
	a := Build("Drive Academy", "Australia/Brisbane", sample(), fixedNow)
	b := Build("Drive Academy", "Australia/Brisbane", sample(), fixedNow.Add(time.Hour))

	uid := func(s string) string {
		for _, line := range strings.Split(s, "\r\n") {
			if strings.HasPrefix(line, "UID:") {
				return line
			}
		}
		return ""
	}
	if uid(a) != uid(b) || uid(a) == "" {
		t.Fatalf("UID changed between generations: %q vs %q", uid(a), uid(b))
	}
}

func TestCommasAndSemicolonsInAnAddressAreEscaped(t *testing.T) {
	// They are field separators to a calendar parser. Unescaped, the
	// location truncates and the instructor drives to half an address.
	events := sample()
	events[0].Location = "Unit 3, 12 Example St; Brisbane"
	ics := Build("Drive Academy", "Australia/Brisbane", events, fixedNow)

	unfolded := strings.ReplaceAll(ics, "\r\n ", "")
	if !strings.Contains(unfolded, `Unit 3\, 12 Example St\; Brisbane`) {
		t.Fatalf("address not escaped:\n%s", unfolded)
	}
}

func TestBackslashesAndNewlinesAreEscaped(t *testing.T) {
	events := sample()
	events[0].Summary = "A \\ B\nsecond line"
	ics := Build("Drive Academy", "Australia/Brisbane", events, fixedNow)

	unfolded := strings.ReplaceAll(ics, "\r\n ", "")
	if !strings.Contains(unfolded, `A \\ B\nsecond line`) {
		t.Fatalf("not escaped:\n%s", unfolded)
	}
}

func TestLongLinesAreFolded(t *testing.T) {
	// Google tolerates long lines; Outlook rejects the whole calendar.
	events := sample()
	events[0].Summary = strings.Repeat("A very long customer name ", 10)
	ics := Build("Drive Academy", "Australia/Brisbane", events, fixedNow)

	for _, line := range strings.Split(ics, "\r\n") {
		if len(line) > 75 {
			t.Fatalf("line is %d octets, over the 75 limit: %q", len(line), line[:40])
		}
	}
	// And folding must be reversible, or the summary is corrupted.
	unfolded := strings.ReplaceAll(ics, "\r\n ", "")
	if !strings.Contains(unfolded, "SUMMARY:"+events[0].Summary) {
		t.Error("the folded summary does not unfold back to the original")
	}
}

func TestAnEmptyCalendarIsStillValid(t *testing.T) {
	// A staff member with nothing booked must get a usable empty calendar,
	// not a parse error in their phone.
	ics := Build("Drive Academy", "Australia/Brisbane", nil, fixedNow)
	if !strings.HasPrefix(ics, "BEGIN:VCALENDAR") || !strings.HasSuffix(ics, "END:VCALENDAR\r\n") {
		t.Fatal("an empty feed is not a well-formed calendar")
	}
	if strings.Contains(ics, "BEGIN:VEVENT") {
		t.Error("an empty feed should contain no events")
	}
}

func TestSummaryReadsUsefullyInADiary(t *testing.T) {
	if got := Summary("Jordan Reilly", "1 hour lesson"); got != "Jordan Reilly — 1 hour lesson" {
		t.Errorf("got %q", got)
	}
	if got := Summary("Jordan Reilly", ""); got != "Jordan Reilly" {
		t.Errorf("got %q", got)
	}
}

func TestFoldingNeverSplitsAMultiByteCharacter(t *testing.T) {
	// The limit is in octets, but cutting inside a character produces
	// mojibake in the diary or a feed the subscriber rejects outright. A
	// customer called "José" in a long address is enough to trigger it.
	events := sample()
	events[0].Location = strings.Repeat("Ünit 3 — José’s place, ", 8)

	ics := Build("Drive Academy", "Australia/Brisbane", events, fixedNow)

	if !utf8.ValidString(ics) {
		t.Fatal("folding split a character and produced invalid UTF-8")
	}
	for _, line := range strings.Split(ics, "\r\n") {
		if len(line) > 75 {
			t.Fatalf("line is %d octets: %q", len(line), line)
		}
	}
	// And it must still unfold back to exactly what went in.
	unfolded := strings.ReplaceAll(ics, "\r\n ", "")
	if !strings.Contains(unfolded, escape(events[0].Location)) {
		t.Fatal("the unfolded location does not match the original")
	}
}

func TestASingleCharacterLongerThanTheLimitIsNotCorrupted(t *testing.T) {
	// Degenerate, but emitting a whole oversized character beats emitting a
	// broken one.
	if got := safeCut("🙂", 2); got != len("🙂") {
		t.Fatalf("safeCut returned %d, want %d", got, len("🙂"))
	}
}
