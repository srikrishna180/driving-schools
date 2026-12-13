package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The warning has to appear on both screens that can cause it, because
// the owner editing either one cannot see the other.
func TestThePricingWarningAppearsWhereThePricesAreSet(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	// A rate high enough to overtake the fixed two-hour price.
	if _, err := s.db.Exec(
		`UPDATE instructors SET hourly_rate = 95
		 WHERE deactivated_at IS NULL AND takes_bookings = 1`); err != nil {
		t.Fatalf("set rate: %v", err)
	}
	s.catalogueChanged()

	for _, path := range []string{"/settings", "/catalogue"} {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(owner)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if !strings.Contains(w.Body.String(), "longer lesson is cheaper") {
			t.Errorf("%s did not warn that a longer lesson had become cheaper", path)
		}
	}
}

// And must stay quiet at a sensible rate, or it becomes wallpaper and
// nobody reads it when it matters.
func TestNoPricingWarningWhenPricesMakeSense(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	if _, err := s.db.Exec(`UPDATE instructors SET hourly_rate = 70`); err != nil {
		t.Fatalf("set rate: %v", err)
	}
	s.catalogueChanged()

	r := httptest.NewRequest("GET", "/catalogue", nil)
	r.AddCookie(owner)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if strings.Contains(w.Body.String(), "longer lesson is cheaper") {
		t.Error("sensible pricing produced a warning")
	}
}
