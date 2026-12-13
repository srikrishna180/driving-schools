package web

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/booking"
)

// A setting that saves and then does nothing is worse than no setting:
// the page agrees with the owner while the booking calendar ignores
// them. The readers were on the compiled-in config, so this pins that
// they are not.
func TestChangingARuleChangesWhatIsOffered(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	post := func(notice, window, buffer string) int {
		form := url.Values{
			"intent": {"rules"}, "notice": {notice},
			"window": {window}, "buffer": {buffer},
		}
		r := httptest.NewRequest("POST", "/settings", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(owner)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}

	if code := post("2", "60", "30"); code != 200 {
		t.Fatalf("saving sensible rules gave %d", code)
	}
	wide := s.school()
	if wide.TravelBufferMinutes != 30 || wide.BookingWindowDays != 60 {
		t.Fatalf("rules did not take: %+v", wide)
	}

	if code := post("2", "7", "120"); code != 200 {
		t.Fatalf("saving gave %d", code)
	}
	narrow := s.school()
	if narrow.TravelBufferMinutes != 120 {
		t.Errorf("buffer = %d, want 120 — the cache kept the old value",
			narrow.TravelBufferMinutes)
	}
	if narrow.BookingWindowDays != 7 {
		t.Errorf("window = %d, want 7", narrow.BookingWindowDays)
	}
}

// Numbers that would empty the calendar are refused with a reason. An
// owner who has just emptied their own diary reads it as an outage,
// and the setting is the last thing they would suspect.
func TestRulesThatWouldEmptyTheCalendarAreRefused(t *testing.T) {
	cases := []struct {
		name  string
		rules booking.Rules
		want  string
	}{
		{"more notice than the window is long",
			booking.Rules{MinimumNoticeHours: 300, BookingWindowDays: 2}, "nobody could book"},
		{"no days at all",
			booking.Rules{MinimumNoticeHours: 2, BookingWindowDays: 0}, "at least one day"},
		{"negative notice",
			booking.Rules{MinimumNoticeHours: -1, BookingWindowDays: 60}, "can't be negative"},
		{"negative travel time",
			booking.Rules{MinimumNoticeHours: 2, BookingWindowDays: 60, TravelBufferMinutes: -5},
			"can't be negative"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := booking.ValidateRules(c.rules)
			if !strings.Contains(got, c.want) {
				t.Errorf("got %q, want something containing %q", got, c.want)
			}
		})
	}

	ok := booking.Rules{MinimumNoticeHours: 2, BookingWindowDays: 60, TravelBufferMinutes: 30}
	if msg := booking.ValidateRules(ok); msg != "" {
		t.Errorf("ordinary rules were refused: %q", msg)
	}
}

// An instructor must not be able to change how the whole school takes
// bookings.
func TestOnlyTheOwnerCanChangeTheBookingRules(t *testing.T) {
	s, h := testServer(t)
	var email string
	if err := s.db.QueryRow(`SELECT u.email FROM user u JOIN instructors i ON i.user_id = u.id
	                         WHERE i.role != 'owner' AND i.deactivated_at IS NULL LIMIT 1`).
		Scan(&email); err != nil {
		t.Skip("no non-owner instructor")
	}

	before := s.school().BookingWindowDays
	form := url.Values{"intent": {"rules"}, "notice": {"2"}, "window": {"3"}, "buffer": {"30"}}
	r := httptest.NewRequest("POST", "/settings", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(signIn(t, s, email))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if s.school().BookingWindowDays != before {
		t.Error("an instructor changed the school's booking window")
	}
}

// Untouched, a school behaves exactly as the binary says. The columns
// are nullable for this reason: there is nothing to seed, and an
// upgrade changes no behaviour.
func TestAnUntouchedSchoolKeepsTheConfiguredRules(t *testing.T) {
	s, _ := testServer(t)
	tenantID, _, _, err := s.tenant()
	if err != nil {
		t.Fatalf("tenant: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE tenants SET minimum_notice_hours = NULL,
	                        booking_window_days = NULL, travel_buffer_minutes = NULL
	                        WHERE id = ?`, tenantID); err != nil {
		t.Fatalf("clear: %v", err)
	}
	s.catalogueChanged()

	live := s.school()
	if live.MinimumNoticeHours != s.cfg.MinimumNoticeHours ||
		live.BookingWindowDays != s.cfg.BookingWindowDays ||
		live.TravelBufferMinutes != s.cfg.TravelBufferMinutes {
		t.Errorf("an unset school drifted from its configuration: %v/%v/%v",
			live.MinimumNoticeHours, live.BookingWindowDays, live.TravelBufferMinutes)
	}
}
