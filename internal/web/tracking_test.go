package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// withKeys gives the server analytics and advertising keys, as a
// configured deployment would have.
func withKeys(s *Server) {
	s.tracking = Tracking{
		AdsID:           "AW-12345",
		AdsPaidLabel:    "paidLabel",
		AdsBookingLabel: "bookingLabel",
	}
}

func get(t *testing.T, h http.Handler, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Nothing third-party is in the page until the visitor has said yes.
//
// Not "loaded but told not to track" — the script tag is never written.
// Many of the people booking here are sixteen and seventeen, and the
// difference matters.
func TestNoTrackerLoadsBeforeConsent(t *testing.T) {
	s, h := testServer(t)
	withKeys(s)

	page := get(t, h, "/").Body.String()

	for _, tag := range []string{"googletagmanager", "gtag"} {
		if strings.Contains(page, tag) {
			t.Errorf("%q was in the page before anybody consented", tag)
		}
	}
	if !strings.Contains(page, "/consent") {
		t.Error("nobody is being asked")
	}
}

func TestTrackersLoadOnceConsentIsGiven(t *testing.T) {
	s, h := testServer(t)
	withKeys(s)

	yes := &http.Cookie{Name: consentCookie, Value: "yes"}
	page := get(t, h, "/", yes).Body.String()

	if !strings.Contains(page, "AW-12345") {
		t.Error("the ads tag did not load for somebody who agreed")
	}
	if strings.Contains(page, "/consent") {
		t.Error("they are still being asked after answering")
	}
}

// A no is an answer. Asking again on the next page is how a banner
// becomes something people click through without reading.
func TestDecliningIsRememberedAndLoadsNothing(t *testing.T) {
	s, h := testServer(t)
	withKeys(s)

	no := &http.Cookie{Name: consentCookie, Value: "no"}
	page := get(t, h, "/", no).Body.String()

	for _, tag := range []string{"googletagmanager"} {
		if strings.Contains(page, tag) {
			t.Errorf("%q loaded for somebody who declined", tag)
		}
	}
	if strings.Contains(page, "/consent") {
		t.Error("somebody who said no is being asked again")
	}
}

// Consent is the thing that has to be proved. A junk cookie is not a
// yes, and neither is the absence of a refusal.
func TestOnlyAnExplicitYesCounts(t *testing.T) {
	s, h := testServer(t)
	withKeys(s)

	for _, value := range []string{"", "true", "1", "YES", "maybe", "nope"} {
		page := get(t, h, "/", &http.Cookie{Name: consentCookie, Value: value}).Body.String()
		if strings.Contains(page, "AW-12345") {
			t.Errorf("a cookie of %q was treated as consent", value)
		}
	}
}

// A clone with no keys asks nobody for anything: there is nothing to
// permit, and a banner that grants permission for nothing is just a
// thing to click.
func TestNoKeysMeansNoBanner(t *testing.T) {
	s, h := testServer(t)
	s.tracking = Tracking{}

	page := get(t, h, "/").Body.String()
	if strings.Contains(page, "/consent") {
		t.Error("a deployment with no analytics asked for consent anyway")
	}
}

// The answer is recorded and sends them back where they were.
func TestAnsweringIsRecorded(t *testing.T) {
	s, h := testServer(t)
	withKeys(s)

	for _, c := range []struct{ answer, want string }{
		{"yes", "yes"}, {"no", "no"}, {"anything-else", "no"},
	} {
		r := httptest.NewRequest("POST", "/consent",
			strings.NewReader("answer="+c.answer+"&from=/pricing"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		var got string
		for _, ck := range w.Result().Cookies() {
			if ck.Name == consentCookie {
				got = ck.Value
			}
		}
		if got != c.want {
			t.Errorf("answering %q stored %q, want %q", c.answer, got, c.want)
		}
	}
}

// An open redirect on the way back out would turn the banner into a way
// to bounce somebody off the site.
func TestTheWayBackCannotLeaveTheSite(t *testing.T) {
	_, h := testServer(t)

	for _, from := range []string{"https://evil.example", "//evil.example", "javascript:alert(1)"} {
		r := httptest.NewRequest("POST", "/consent",
			strings.NewReader("answer=yes&from="+from))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if loc := w.Header().Get("Location"); strings.Contains(loc, "evil") ||
			strings.HasPrefix(loc, "javascript:") {
			t.Errorf("from=%q redirected to %q", from, loc)
		}
	}
}

// The conversion has to name the Ads account and the label for that
// specific action. Get it wrong and Google records the sale against
// the wrong conversion, or silently against none — and nothing on the
// page looks broken either way.
func TestAConversionNamesItsAccountAndLabel(t *testing.T) {
	s := &Server{tracking: Tracking{
		AdsID:        "AW-12345",
		AdsPaidLabel: "paidLabel",
	}}
	r := httptest.NewRequest("GET", "/receipt/abc", nil)
	r.AddCookie(&http.Cookie{Name: consentCookie, Value: "yes"})

	v := s.conversion(r, "booking_paid", s.tracking.AdsPaidLabel, "bk_1", 70)

	if !v.Consented {
		t.Fatal("a consented request produced no conversion")
	}
	if v.SendTo != "AW-12345/paidLabel" {
		t.Errorf("send_to = %q, want AW-12345/paidLabel", v.SendTo)
	}
	// The money, not a stand-in: an Ads account optimising against a
	// made-up number optimises for the wrong bookings.
	if v.Value != 70 {
		t.Errorf("value = %v, want the real price", v.Value)
	}
	// Google de-duplicates on this, so a refresh is not a second sale.
	if v.Ref != "bk_1" {
		t.Errorf("ref = %q, want the booking id", v.Ref)
	}
}

// A funnel step nobody chose to bid on reports nowhere, rather than
// reporting against the account with an empty label — which Google
// reads as a different conversion entirely.
func TestAStepWithNoLabelReportsNowhere(t *testing.T) {
	s := &Server{tracking: Tracking{AdsID: "AW-12345"}}
	r := httptest.NewRequest("GET", "/x", nil)
	r.AddCookie(&http.Cookie{Name: consentCookie, Value: "yes"})

	v := s.conversion(r, "booking_started", "", "bk_1", 70)
	if v.SendTo != "" {
		t.Errorf("send_to = %q, want empty when no label is configured", v.SendTo)
	}
}

// Someone who declined is not tracked, conversion or not. An
// un-consented conversion is still tracking.
func TestNoConversionWithoutConsent(t *testing.T) {
	s := &Server{tracking: Tracking{AdsID: "AW-12345", AdsPaidLabel: "l"}}
	r := httptest.NewRequest("GET", "/receipt/abc", nil)
	r.AddCookie(&http.Cookie{Name: consentCookie, Value: "no"})

	if v := s.conversion(r, "booking_paid", "l", "bk_1", 70); v.Consented {
		t.Error("a conversion was built for somebody who declined")
	}
}
