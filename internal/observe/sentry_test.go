package observe

import (
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"
)

// Every reported error here is about a real person's driving lesson.
// Sentry cannot know which of our fields are personal, so if this
// stops working nobody finds out until customer data is sitting in a
// third party the customer never agreed to.
func TestScrubRemovesPersonalData(t *testing.T) {
	event := &sentry.Event{
		Request: &sentry.Request{
			URL:         "https://driveacademy.au/bookings?email=learner@example.com&phone=0412345678",
			QueryString: "email=learner@example.com&phone=0412345678",
			Cookies:     "session=secret-token; other=value",
			Data:        `{"address":"12 Smith St"}`,
			Headers: map[string]string{
				"Cookie":          "session=secret-token",
				"Authorization":   "Bearer secret",
				"X-Forwarded-For": "203.0.113.9",
				"User-Agent":      "Mozilla/5.0",
			},
		},
		User: sentry.User{
			ID:        "user_123",
			Email:     "learner@example.com",
			IPAddress: "203.0.113.9",
			Name:      "A Learner",
		},
	}

	got := scrub(event, nil)

	// The path says which handler broke, which is the useful part. The
	// query string is where the personal data lives.
	if strings.Contains(got.Request.URL, "?") {
		t.Errorf("the query string survived: %q", got.Request.URL)
	}
	for _, leak := range []string{"learner@example.com", "0412345678"} {
		if strings.Contains(got.Request.URL, leak) {
			t.Errorf("%q reached the URL", leak)
		}
	}
	if got.Request.URL != "https://driveacademy.au/bookings" {
		t.Errorf("path = %q, want the bare path kept", got.Request.URL)
	}

	for name, v := range map[string]string{
		"query string": got.Request.QueryString,
		"cookies":      got.Request.Cookies,
		"body":         got.Request.Data,
	} {
		if v != "" {
			t.Errorf("%s survived: %q", name, v)
		}
	}

	for _, h := range []string{"Cookie", "Authorization", "X-Forwarded-For"} {
		if _, ok := got.Request.Headers[h]; ok {
			t.Errorf("header %s survived", h)
		}
	}
	// Not everything goes: the browser is diagnostic and identifies
	// nobody.
	if got.Request.Headers["User-Agent"] == "" {
		t.Error("User-Agent was dropped; it is diagnostic, not personal")
	}

	// Knowing which user hit a bug is occasionally useful and always a
	// disclosure.
	// sentry.User holds a map, so it compares field by field.
	u := got.User
	if u.ID != "" || u.Email != "" || u.IPAddress != "" || u.Name != "" ||
		u.Username != "" || len(u.Data) > 0 {
		t.Errorf("the signed-in person survived: %+v", u)
	}
}

// Headers are matched case-insensitively: Go canonicalises them, but a
// proxy or a future caller may not.
func TestScrubMatchesHeadersWhateverTheCase(t *testing.T) {
	event := &sentry.Event{Request: &sentry.Request{
		Headers: map[string]string{"cookie": "a=b", "AUTHORIZATION": "Bearer x"},
	}}
	got := scrub(event, nil)
	if len(got.Request.Headers) != 0 {
		t.Errorf("lower- and upper-case headers survived: %v", got.Request.Headers)
	}
}

// An event with no request at all must not panic the reporter. The
// slog handler produces exactly these.
func TestScrubHandlesAnEventWithNoRequest(t *testing.T) {
	got := scrub(&sentry.Event{Message: "something broke"}, nil)
	if got == nil || got.Message != "something broke" {
		t.Error("an event without a request was mangled")
	}
}

// No DSN is a valid configuration, not a failure: it is the normal
// state of a fresh clone and of development.
func TestWithoutADsnReportingIsOff(t *testing.T) {
	t.Setenv("SENTRY_DSN", "")
	flush, enabled := Start("test")
	if enabled {
		t.Error("reporting claimed to be on with no DSN")
	}
	flush() // must not panic
}
