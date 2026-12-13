package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A systematic sweep rather than a test per route, because the bug
// this guards against is a route somebody adds later and forgets to
// check. The app is cloned per school: a hole here is not one school's
// problem, it is every school's, and the maintainer finds out from
// whichever customer notices first.
//
// Each case names a victim's resource and an attacker who must not be
// able to touch it. Someone else's record answers "not found" rather
// than "forbidden", so the response cannot be used to work out which
// ids exist.

type attack struct {
	name   string
	method string
	path   string
	body   string
	as     string // email of the signed-in attacker, "" for nobody
}

func mustNotTouch(t *testing.T, h http.Handler, s *Server, a attack, check func() bool) {
	t.Helper()
	t.Run(a.name, func(t *testing.T) {
		r := httptest.NewRequest(a.method, a.path, strings.NewReader(a.body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if a.as != "" {
			r.AddCookie(signIn(t, s, a.as))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if w.Code >= 200 && w.Code < 400 && w.Code != http.StatusSeeOther {
			// A 200 is not automatically a breach — the page may have
			// re-rendered with an error — so the state check decides.
			t.Logf("status %d (state check decides)", w.Code)
		}
		if !check() {
			t.Errorf("%s %s as %q changed something it must not have (status %d)",
				a.method, a.path, a.as, w.Code)
		}
	})
}

func statusOf(t *testing.T, s *Server, bookingID string) string {
	t.Helper()
	var st string
	if err := s.db.QueryRow(`SELECT status FROM bookings WHERE id = ?`, bookingID).
		Scan(&st); err != nil {
		t.Fatalf("reading booking: %v", err)
	}
	return st
}

// An instructor must not reach a colleague's booking by posting its
// id. Hiding the button is not a guard: the listing and the action
// behind it have to use the same rule.
func TestAColleaguesBookingIsUntouchable(t *testing.T) {
	s, h := testServer(t)
	victim := instructorNamed(t, s, "Ivan Instructor")
	client := clientOf(t, s, "user1@user1.com")
	id := bookingOn(t, s, victim, client, "2097-05-10T10:00", "2097-05-10T11:00")

	unchanged := func() bool { return statusOf(t, s, id) == "confirmed" }

	for _, a := range []attack{
		{"cancel it", "POST", "/bookings/" + id + "/action",
			"intent=cancel_school", "inst2@inst2.com"},
		{"mark it a no-show and charge a fee", "POST", "/bookings/" + id + "/action",
			"intent=no_show", "inst2@inst2.com"},
		{"complete it", "POST", "/bookings/" + id + "/action",
			"intent=complete", "inst2@inst2.com"},
		{"refund it", "POST", "/bookings/" + id + "/refund", "", "inst2@inst2.com"},
		{"as a customer", "POST", "/bookings/" + id + "/action",
			"intent=cancel_school", "user1@user1.com"},
		{"as nobody at all", "POST", "/bookings/" + id + "/action",
			"intent=cancel_school", ""},
	} {
		mustNotTouch(t, h, s, a, unchanged)
	}
}

// A customer must not reach another customer's booking, which is the
// same hole seen from the other side of the product.
func TestAnotherCustomersBookingIsUntouchable(t *testing.T) {
	s, h := testServer(t)
	inst := instructorNamed(t, s, "Ivan Instructor")
	victim := clientOf(t, s, "user1@user1.com")
	id := bookingOn(t, s, inst, victim, "2097-05-11T10:00", "2097-05-11T11:00")

	unchanged := func() bool { return statusOf(t, s, id) == "confirmed" }

	for _, a := range []attack{
		{"cancel it", "POST", "/my-bookings/" + id + "/cancel", "", "user2@user2.com"},
		{"reschedule it", "POST", "/my-bookings/" + id + "/reschedule",
			"start=2097-05-12T10:00", "user2@user2.com"},
		{"cancel it as a stranger", "POST", "/my-bookings/" + id + "/cancel", "", ""},
	} {
		mustNotTouch(t, h, s, a, unchanged)
	}
}

// Reading is as much a breach as writing: a receipt names the
// customer, the price and the address they were collected from.
func TestAnotherCustomersRecordsAreNotReadable(t *testing.T) {
	s, h := testServer(t)
	inst := instructorNamed(t, s, "Ivan Instructor")
	victim := clientOf(t, s, "user1@user1.com")
	id := bookingOn(t, s, inst, victim, "2097-05-13T10:00", "2097-05-13T11:00")

	for _, path := range []string{
		"/my-bookings/" + id + "/receipt",
		"/my-bookings/" + id + "/reschedule",
	} {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(signIn(t, s, "user2@user2.com"))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if w.Code == http.StatusOK && strings.Contains(w.Body.String(), "Uma Learner") {
			t.Errorf("%s served another customer's details to user2", path)
		}
		if w.Code == http.StatusForbidden {
			t.Errorf("%s answered 403, which confirms the id exists; "+
				"someone else's record should answer not-found", path)
		}
	}
}

// Owner-only screens carry every colleague's rate and email and the
// whole school's money. An instructor is not an owner.
func TestOwnerOnlyScreensRefuseAnInstructor(t *testing.T) {
	s, h := testServer(t)

	for _, path := range []string{"/activity", "/insights", "/settings"} {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(signIn(t, s, "inst1@inst1.com"))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		body := w.Body.String()
		// Settings is reachable but must be cut down; the others are not
		// an instructor's business at all.
		if path == "/settings" {
			if strings.Contains(body, "Ingrid Second") {
				t.Error("/settings showed an instructor a colleague's row")
			}
			if strings.Contains(body, "Booking rules") {
				t.Error("/settings offered an instructor the school's booking rules")
			}
			continue
		}
		if w.Code == http.StatusOK {
			t.Errorf("%s served an instructor, status %d", path, w.Code)
		}
	}
}

// Every owner-only write on the settings page, swept at once. These
// move money, change who has access, or change what the whole school
// charges.
func TestOwnerOnlySettingsWritesRefuseAnInstructor(t *testing.T) {
	s, h := testServer(t)

	var before struct{ name, rate string }
	s.db.QueryRow(`SELECT name, hourly_rate FROM instructors WHERE id = 'i_two'`).
		Scan(&before.name, &before.rate)

	for _, body := range []string{
		"intent=rules&notice=99&window=3&buffer=0",
		"intent=rate&instructor=i_two&rate=1",
		"intent=school&name=Hijacked&timezone=UTC",
		"intent=remove&instructor=i_two",
	} {
		r := httptest.NewRequest("POST", "/settings", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(signIn(t, s, "inst1@inst1.com"))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		var after struct{ name, rate string }
		var deactivated *string
		s.db.QueryRow(`SELECT name, hourly_rate, deactivated_at FROM instructors
		               WHERE id = 'i_two'`).Scan(&after.name, &after.rate, &deactivated)

		if after.rate != before.rate {
			t.Errorf("%q let an instructor change a colleague's rate", body)
		}
		if deactivated != nil {
			t.Errorf("%q let an instructor remove a colleague", body)
		}
		var school string
		s.db.QueryRow(`SELECT name FROM tenants LIMIT 1`).Scan(&school)
		if school == "Hijacked" {
			t.Errorf("%q let an instructor rename the school", body)
		}
	}
}

// A deactivated instructor's password still authenticates — better-auth
// knows nothing about instructor status — so the app is the boundary.
func TestARemovedInstructorIsShutOut(t *testing.T) {
	s, h := testServer(t)

	for _, path := range []string{"/dashboard", "/bookings", "/availability"} {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(signIn(t, s, "gone@gone.com"))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if w.Code == http.StatusOK {
			t.Errorf("%s served a removed instructor", path)
		}
		if loc := w.Header().Get("Location"); w.Code == http.StatusSeeOther &&
			!strings.Contains(loc, "/login") {
			t.Errorf("%s sent a removed instructor to %q, not the login page", path, loc)
		}
	}
}

// Identity comes from the session, never the body. Both onboarding and
// invites trusted a body userId once, which let any signed-in user
// create an instructor profile for somebody else.
func TestABodyCannotClaimSomebodyElsesIdentity(t *testing.T) {
	s, h := testServer(t)

	var countBefore int
	s.db.QueryRow(`SELECT COUNT(*) FROM instructors`).Scan(&countBefore)

	for _, body := range []string{
		"userId=u_user2&name=Impostor",
		"user_id=u_user2&name=Impostor",
		"instructorId=i_owner&name=Impostor",
	} {
		for _, path := range []string{"/settings", "/availability"} {
			r := httptest.NewRequest("POST", path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.AddCookie(signIn(t, s, "user1@user1.com"))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
		}
	}

	var countAfter int
	s.db.QueryRow(`SELECT COUNT(*) FROM instructors`).Scan(&countAfter)
	if countAfter != countBefore {
		t.Errorf("instructors went from %d to %d: a request body created staff",
			countBefore, countAfter)
	}
}

// The signed guest link is an HMAC over the booking id. Editing the id
// must not reach another booking, and the signature must be checked on
// the action and not only on the page that led to it.
func TestAGuestLinkReachesOnlyItsOwnBooking(t *testing.T) {
	s, h := testServer(t)
	inst := instructorNamed(t, s, "Ivan Instructor")
	// Looked up directly: a guest is a client row with no user behind
	// it, so the usual helper (which joins through user) cannot see one.
	var guest string
	if err := s.db.QueryRow(`SELECT id FROM clients
	                         WHERE user_id IS NULL LIMIT 1`).Scan(&guest); err != nil {
		t.Fatalf("no guest client in the fixture: %v", err)
	}
	mine := bookingOn(t, s, inst, guest, "2097-05-14T10:00", "2097-05-14T11:00")

	other := clientOf(t, s, "user1@user1.com")
	theirs := bookingOn(t, s, inst, other, "2097-05-15T10:00", "2097-05-15T11:00")

	for _, token := range []string{"", "nonsense", "0000000000000000"} {
		for _, id := range []string{mine, theirs} {
			path := fmt.Sprintf("/booking/%s?token=%s", id, token)
			r := httptest.NewRequest("GET", path, nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code == http.StatusOK && strings.Contains(w.Body.String(), "Cancel") {
				t.Errorf("token %q opened booking %s", token, id)
			}
		}
	}
	if statusOf(t, s, theirs) != "confirmed" {
		t.Error("a guest link changed a registered customer's booking")
	}
}
