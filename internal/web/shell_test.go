package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// shellOf signs in as the owner and returns the rendered dashboard.
func shellOf(t *testing.T) string {
	t.Helper()
	s, h := testServer(t)
	req := httptest.NewRequest("GET", "/dashboard", nil)
	req.AddCookie(signIn(t, s, "owner@owner.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("dashboard returned %d", w.Code)
	}
	return w.Body.String()
}

// The sidebar used to sit inside the shell's centred max-width wrapper, so
// above 1400px it floated away from the edge of the screen with a strip of
// page showing to its left. The measure belongs to the content now. A
// screenshot cannot be asserted on, but the container that caused it can.
func TestNavigationIsNotInsideTheCentredWrapper(t *testing.T) {
	body := shellOf(t)

	aside := strings.Index(body, `class="sidebar"`)
	if aside < 0 {
		t.Fatal("no sidebar in the signed-in chrome")
	}
	if before := body[:aside]; strings.Contains(before, "mx-auto") {
		t.Error("something centres the shell above the sidebar; it will not sit against the left edge")
	}
	if !strings.Contains(body, "app-measure") {
		t.Error("the content has no measure of its own, so it will run the full width of a wide screen")
	}
}

// The rail is only useful if it survives a click on a link, and navigation
// here is a full page load. The state is read before first paint from a
// script in the head; deferred, every page would paint open and then jump.
func TestTheSidebarStateIsAppliedBeforeFirstPaint(t *testing.T) {
	body := shellOf(t)

	head := body[:strings.Index(body, "<body")]
	if !strings.Contains(head, `localStorage.getItem("nav")`) {
		t.Fatal("the sidebar state is not restored in the head; it will flash open on every page")
	}
	if i := strings.Index(head, `localStorage.getItem("nav")`); strings.Contains(head[:i], "defer") {
		// The htmx tag is deferred and sits above this one, so only look
		// at the script element itself.
		open := strings.LastIndex(head[:i], "<script")
		if strings.Contains(head[open:i], "defer") {
			t.Error("the state script is deferred, so it runs after the first paint")
		}
	}
	if !strings.Contains(body, "data-nav-toggle") {
		t.Error("there is no control to collapse the sidebar with")
	}
}

// In the rail the icon is all that is left, so a hover has to say where it
// goes — built from the same string the link renders, or the two drift.
func TestEveryRailIconCanSayWhatItIs(t *testing.T) {
	body := shellOf(t)

	for _, label := range []string{"Today", "Lessons", "Hours", "Learners", "Settings"} {
		if !strings.Contains(body, `data-label="`+label+`"`) {
			t.Errorf("%q has no label for the collapsed rail", label)
		}
	}
}

// The lessons list rendered the status column straight from the database,
// so "no_show" appeared on screen with its underscore beside properly
// written English.
func TestTheLessonsListSpellsItsStatuses(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, _ := seedBooking(t, s, "user2@user2.com", -6)
	if _, err := s.db.Exec(`UPDATE bookings SET status = 'no_show' WHERE id = ?`, id); err != nil {
		t.Fatalf("seeding a no-show: %v", err)
	}

	r := httptest.NewRequest("GET", "/bookings", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if !strings.Contains(body, "No show") {
		t.Error("the status is not spelled out on the lessons list")
	}
	if strings.Contains(body, ">no_show<") {
		t.Error("the raw column value is on screen")
	}
}
