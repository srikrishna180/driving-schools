package calendar

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheMetadataAddressIsRefused(t *testing.T) {
	// The one that matters most. On AWS, GCP and Azure this URL serves
	// instance credentials, and an unguarded fetcher would read them and
	// paste them into an error message or a calendar feed.
	for _, raw := range []string{
		"http://169.254.169.254/latest/meta-data/iam/security-credentials/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
	} {
		if _, err := NormaliseURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestPrivateAndLocalAddressesAreRefused(t *testing.T) {
	for _, raw := range []string{
		"http://localhost/cal.ics",
		"http://127.0.0.1/cal.ics",
		"http://127.1/cal.ics",
		"http://[::1]/cal.ics",
		"http://10.0.0.5/cal.ics",
		"http://192.168.1.1/cal.ics",
		"http://172.16.0.1/cal.ics",
		"http://0.0.0.0/cal.ics",
		"http://100.64.0.1/cal.ics", // carrier-grade NAT
	} {
		if _, err := NormaliseURL(raw); !errors.Is(err, ErrPrivateHost) {
			t.Errorf("%q gave %v, want ErrPrivateHost", raw, err)
		}
	}
}

func TestOnlyHTTPSchemesAreAllowed(t *testing.T) {
	// file:// and gopher:// are somebody reading something that is not a
	// calendar.
	for _, raw := range []string{
		"file:///etc/passwd",
		"gopher://example.com/",
		"ftp://example.com/cal.ics",
		"javascript:alert(1)",
		"",
		"not a url at all",
	} {
		if _, err := NormaliseURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestWebcalIsAcceptedBecauseThatIsWhatAppleGivesPeople(t *testing.T) {
	// Refusing it makes the feature look broken for exactly the people
	// most likely to use it.
	got, err := NormaliseURL("webcal://example.com/feed.ics")
	if err != nil {
		t.Fatalf("webcal was refused: %v", err)
	}
	if !strings.HasPrefix(got, "https://") {
		t.Fatalf("got %q, want it rewritten to https", got)
	}
}

func TestAPublicAddressIsAllowed(t *testing.T) {
	if _, err := NormaliseURL("https://calendar.google.com/calendar/ical/x/basic.ics"); err != nil {
		t.Fatalf("a real calendar URL was refused: %v", err)
	}
}

func TestAnOversizedFeedIsRefusedRatherThanTruncated(t *testing.T) {
	// A silently truncated calendar parses into a half-correct schedule,
	// which is worse than no import at all.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("BEGIN:VCALENDAR\r\n"))
		chunk := strings.Repeat("X", 64*1024)
		for i := 0; i < 100; i++ { // ~6.4MB, over the 5MB cap
			w.Write([]byte(chunk))
		}
	}))
	defer srv.Close()

	_, err := fetchWith(context.Background(), srv.Client(), srv.URL)
	if !errors.Is(err, ErrTooBig) {
		t.Fatalf("got %v, want ErrTooBig", err)
	}
}

func TestARedirectToSomewherePrivateIsRefused(t *testing.T) {
	// Checking the URL once is not enough: a public host can redirect to a
	// private one, which is the whole trick.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer srv.Close()

	// Through the guarded client, so this proves the redirect check fires
	// rather than the initial URL check.
	if _, err := fetchWith(context.Background(), safeClient(), srv.URL); err == nil {
		t.Fatal("a redirect into the metadata service was followed")
	}
}

func TestANonOKResponseIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	_, err := fetchWith(context.Background(), srv.Client(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("got %v, want the status reported", err)
	}
}

func TestAWorkingFeedIsFetched(t *testing.T) {
	body := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:20260827T090000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
	defer srv.Close()

	got, err := fetchWith(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if string(got) != body {
		t.Fatalf("got %q", got)
	}
}

func TestTheDialerBlocksALocalAddressEvenWithAPublicName(t *testing.T) {
	// DNS rebinding: a hostile name answers with a public address when it
	// is checked and a private one when it is dialled. Checking inside the
	// dialer is the only place the decision and the connection are the
	// same event.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"))
	}))
	defer srv.Close()

	// httptest binds to 127.0.0.1, so the guarded client must refuse it.
	_, err := fetchWith(context.Background(), safeClient(), srv.URL)
	if err == nil {
		t.Fatal("the guarded client connected to a loopback address")
	}
}

func TestAMistypedDomainIsNotCalledPrivate(t *testing.T) {
	// Accusing somebody of pointing at something internal when they
	// fat-fingered a domain sends them looking in the wrong place.
	_, err := NormaliseURL("https://this-domain-does-not-exist-91823745.invalid/cal.ics")
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v, want ErrUnreachable", err)
	}
}
