package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// deactivate removes somebody from the team the way the settings page does.
func deactivate(t *testing.T, s *Server, email string) {
	t.Helper()
	if _, err := s.db.Exec(`
		UPDATE instructors SET deactivated_at = CURRENT_TIMESTAMP
		WHERE user_id = (SELECT id FROM user WHERE email = ?)`, email); err != nil {
		t.Fatalf("deactivating %s: %v", email, err)
	}
}

// A removed instructor's password still works — the app ends their
// access, not the credential — so they can sign in and then reach for the
// dashboard out of habit. The dashboard sent them to the login page and
// the login page sent them straight back, because it bounced every
// signed-in visitor to /dashboard. The browser gave up with "too many
// redirects" instead of ever showing the explanation.
//
// Follows the chain rather than checking one hop: a loop is only visible
// from more than one step.
func TestARemovedInstructorIsNotSentRoundInCircles(t *testing.T) {
	s, h := testServer(t)
	const email = "inst1@inst1.com"
	cookie := signIn(t, s, email)
	deactivate(t, s, email)

	path := "/dashboard"
	seen := map[string]bool{}
	for hop := 0; hop < 12; hop++ {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		if w.Code < 300 || w.Code >= 400 {
			// Reached a real page. That is the whole requirement.
			if !strings.Contains(w.Body.String(), "no longer on the team") {
				t.Errorf("landed on %s with no explanation of what happened", path)
			}
			return
		}
		next := w.Header().Get("Location")
		if seen[next] {
			t.Fatalf("redirect loop: %s came round again (chain reached %s)", next, path)
		}
		seen[next] = true
		path = next
	}
	t.Fatal("still redirecting after 12 hops")
}

// And the ordinary cases must keep working.
func TestLoginSendsEachKindOfVisitorSomewhereSensible(t *testing.T) {
	s, h := testServer(t)

	for _, c := range []struct {
		who, email, want string
	}{
		{"an owner", "owner@owner.com", "/dashboard"},
		{"an instructor", "inst1@inst1.com", "/dashboard"},
		{"a customer", "user1@user1.com", "/my-bookings"},
	} {
		req := httptest.NewRequest("GET", "/login", nil)
		req.AddCookie(signIn(t, s, c.email))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		if got := w.Header().Get("Location"); got != c.want {
			t.Errorf("%s visiting /login went to %q, wanted %q", c.who, got, c.want)
		}
	}

	// Nobody signed in still gets the form itself.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
	if w.Code != http.StatusOK {
		t.Errorf("the login form answered %d to a signed-out visitor", w.Code)
	}
}

// Removing somebody who is still booked must say so before it acts —
// their working week is cleared and their sign-in taken away, and the
// lessons used to be left pointing at them, so learners kept an
// appointment with somebody who could no longer turn up.
func TestRemovingSomebodyShowsWhatItStrandsFirst(t *testing.T) {
	s, h := testServer(t)

	var victim string
	if err := s.db.QueryRow(`SELECT i.id FROM instructors i JOIN user u ON u.id = i.user_id
	                         WHERE u.email = ?`, "inst1@inst1.com").Scan(&victim); err != nil {
		t.Skipf("no second instructor seeded: %v", err)
	}
	bookingOn(t, s, victim, clientOf(t, s, "user1@user1.com"),
		"2097-06-02T10:00", "2097-06-02T11:00")

	form := url.Values{"intent": {"remove"}, "instructor": {victim}}
	req := httptest.NewRequest("POST", "/settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(signIn(t, s, "owner@owner.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if !strings.Contains(w.Body.String(), "still booked for these lessons") {
		t.Error("removal did not show the lessons it would strand")
	}

	// And nothing has happened yet.
	var gone int
	s.db.QueryRow(`SELECT count(*) FROM instructors
	               WHERE id = ? AND deactivated_at IS NOT NULL`, victim).Scan(&gone)
	if gone != 0 {
		t.Error("they were removed before the owner had chosen")
	}
}
