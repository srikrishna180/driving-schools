package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnInstructorGetsTheirPasswordAndNothingElseOnSettings(t *testing.T) {
	// CLAUDE.md records the original defect: instructors saw every
	// colleague's rate and email here, disabled in the markup so the
	// action refused their submit — but the data was still in the
	// response.
	//
	// They reach the page now, because changing your own password is
	// something every role has to be able to do and this is where it
	// lives. What they must not reach is anybody else's business, and
	// the guard for that is in the builder, not the template: a card
	// that is hidden has still been rendered into the page.
	s, h := testServer(t)

	var email, colleague string
	err := s.db.QueryRow(`SELECT u.email FROM user u JOIN instructors i ON i.user_id = u.id
	                      WHERE i.role != 'owner' AND i.deactivated_at IS NULL LIMIT 1`).Scan(&email)
	if err != nil {
		t.Skip("no non-owner instructor")
	}
	s.db.QueryRow(`SELECT COALESCE(email, '') FROM instructors
	               WHERE role = 'owner' LIMIT 1`).Scan(&colleague)
	givePassword(t, s, email, "123")

	r := httptest.NewRequest("GET", "/settings", nil)
	r.AddCookie(signIn(t, s, email))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("an instructor got %d from /settings, want 200", w.Code)
	}
	page := w.Body.String()

	if !strings.Contains(page, "Change password") {
		t.Error("the one thing an instructor comes here for is missing")
	}
	if colleague != "" && strings.Contains(page, colleague) {
		t.Errorf("a colleague's address (%s) was sent to an instructor", colleague)
	}
	for _, leak := range []string{"Hourly rate", "Cancellation terms", "Add an instructor",
		"Transfer ownership", "Remove"} {
		if strings.Contains(page, leak) {
			t.Errorf("%q reached an instructor's settings page", leak)
		}
	}
}

// The owner still gets all of it, or the guard above is just a broken page.
func TestTheOwnerStillSeesTheWholeSettingsPage(t *testing.T) {
	s, h := testServer(t)
	givePassword(t, s, "owner@owner.com", "123")
	r := httptest.NewRequest("GET", "/settings", nil)
	r.AddCookie(signIn(t, s, "owner@owner.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("the owner got %d from /settings", w.Code)
	}
	page := w.Body.String()
	for _, want := range []string{"Hourly rate", "Cancellation terms",
		"Add an instructor", "Change password"} {
		if !strings.Contains(page, want) {
			t.Errorf("the owner's settings page is missing %q", want)
		}
	}
}

func TestTheOwnerCannotRemoveThemselves(t *testing.T) {
	// It would lock the school out of its own settings, and leave a school
	// with no owner — which breaks every role check in the app.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var ownerInstructor string
	s.db.QueryRow(`SELECT i.id FROM instructors i JOIN user u ON u.id = i.user_id
	               WHERE u.email = 'owner@owner.com'`).Scan(&ownerInstructor)

	r := httptest.NewRequest("POST", "/settings",
		strings.NewReader("intent=remove&instructor="+ownerInstructor))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var gone bool
	s.db.QueryRow("SELECT deactivated_at IS NOT NULL FROM instructors WHERE id = ?",
		ownerInstructor).Scan(&gone)
	if gone {
		t.Fatal("the owner removed themselves")
	}
	if !strings.Contains(w.Body.String(), "remove yourself") {
		t.Errorf("the refusal did not explain itself: %s", w.Body.String())
	}
}

func TestAnUnknownTimezoneIsRefused(t *testing.T) {
	// Storing a zone the server cannot resolve silently shifts every
	// displayed time and surfaces months later as a scheduling bug.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var before string
	s.db.QueryRow("SELECT timezone FROM tenants LIMIT 1").Scan(&before)

	r := httptest.NewRequest("POST", "/settings",
		strings.NewReader("intent=school&name=Drive+Academy&timezone=Mars/Olympus"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var after string
	s.db.QueryRow("SELECT timezone FROM tenants LIMIT 1").Scan(&after)
	if after != before {
		t.Errorf("timezone became %q", after)
	}
	if !strings.Contains(w.Body.String(), "timezone isn") {
		t.Errorf("the refusal did not explain itself: %s", w.Body.String())
	}
}

func TestRemovingSomebodyKeepsTheirHistory(t *testing.T) {
	// Never delete an instructors row: bookings, cancellations and the
	// refund audit log reference it, and "who taught this lesson" has to
	// stay answerable.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var id string
	err := s.db.QueryRow(`SELECT id FROM instructors
	                      WHERE role != 'owner' AND deactivated_at IS NULL LIMIT 1`).Scan(&id)
	if err != nil {
		t.Skip("no removable instructor")
	}
	t.Cleanup(func() { s.db.Exec("UPDATE instructors SET deactivated_at = NULL WHERE id = ?", id) })

	r := httptest.NewRequest("POST", "/settings",
		strings.NewReader("intent=remove&instructor="+id))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	h.ServeHTTP(httptest.NewRecorder(), r)

	var exists, deactivated bool
	s.db.QueryRow("SELECT count(*) > 0, max(deactivated_at IS NOT NULL) FROM instructors WHERE id = ?", id).
		Scan(&exists, &deactivated)
	if !exists {
		t.Fatal("the instructor row was deleted")
	}
	if !deactivated {
		t.Error("the instructor was not deactivated")
	}
	// Forward-looking scheduling is cleared; the template rows go entirely.
	var templates int
	s.db.QueryRow("SELECT count(*) FROM availability_templates WHERE instructor_id = ?", id).Scan(&templates)
	if templates != 0 {
		t.Errorf("%d template rows survived removal", templates)
	}
}

func TestOwnershipTransferLeavesExactlyOneOwner(t *testing.T) {
	// There is no database constraint stopping two owners or none, and
	// either breaks every role === "owner" check in the app. Both role
	// changes happen in one transaction.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var target string
	err := s.db.QueryRow(`SELECT id FROM instructors
	                      WHERE role != 'owner' AND deactivated_at IS NULL LIMIT 1`).Scan(&target)
	if err != nil {
		t.Skip("nobody to transfer to")
	}
	var original string
	s.db.QueryRow(`SELECT i.id FROM instructors i JOIN user u ON u.id = i.user_id
	               WHERE u.email = 'owner@owner.com'`).Scan(&original)
	t.Cleanup(func() {
		s.db.Exec("UPDATE instructors SET role = 'owner' WHERE id = ?", original)
		s.db.Exec("UPDATE instructors SET role = 'instructor' WHERE id = ?", target)
	})

	r := httptest.NewRequest("POST", "/settings",
		strings.NewReader("intent=transfer&instructor="+target))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	h.ServeHTTP(httptest.NewRecorder(), r)

	var owners int
	s.db.QueryRow("SELECT count(*) FROM instructors WHERE role = 'owner' AND tenant_id = (SELECT tenant_id FROM instructors WHERE id = ?)", target).Scan(&owners)
	if owners != 1 {
		t.Fatalf("%d owners after the transfer, want exactly 1", owners)
	}
	var newRole string
	s.db.QueryRow("SELECT role FROM instructors WHERE id = ?", target).Scan(&newRole)
	if newRole != "owner" {
		t.Errorf("the target is %q", newRole)
	}
	// And the person who transferred it lost owner access on the spot.
	var oldRole string
	s.db.QueryRow("SELECT role FROM instructors WHERE id = ?", original).Scan(&oldRole)
	if oldRole == "owner" {
		t.Error("the previous owner kept owner access")
	}
}

func TestYouCannotHandTheSchoolToSomebodyRemoved(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var target string
	err := s.db.QueryRow(`SELECT id FROM instructors WHERE role != 'owner' LIMIT 1`).Scan(&target)
	if err != nil {
		t.Skip("nobody to transfer to")
	}
	s.db.Exec("UPDATE instructors SET deactivated_at = CURRENT_TIMESTAMP WHERE id = ?", target)
	t.Cleanup(func() { s.db.Exec("UPDATE instructors SET deactivated_at = NULL WHERE id = ?", target) })

	r := httptest.NewRequest("POST", "/settings",
		strings.NewReader("intent=transfer&instructor="+target))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var role string
	s.db.QueryRow("SELECT role FROM instructors WHERE id = ?", target).Scan(&role)
	if role == "owner" {
		t.Fatal("the school was handed to somebody who had been removed")
	}
	if !strings.Contains(w.Body.String(), "been removed") {
		t.Errorf("the refusal did not explain itself: %s", w.Body.String())
	}
}

// .tick is the 18px checkbox style. It had been put on the <label> that
// wraps a checkbox, which sized the label to 18px too — so "Automatic"
// and "Manual" were printed on top of one another in the team list.
func TestTheTransmissionTicksAreNotStackedOnTopOfEachOther(t *testing.T) {
	s, h := testServer(t)
	r := httptest.NewRequest("GET", "/settings", nil)
	r.AddCookie(signIn(t, s, "owner@owner.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if strings.Contains(body, `<label class="tick">`) {
		t.Error("the checkbox style is on the label; its words will overlap")
	}
	if !strings.Contains(body, `class="check"`) {
		t.Error("the checkbox-and-words wrapper is missing")
	}
	if !strings.Contains(body, "Teaches in") {
		t.Error("the transmission ticks have no heading, so the two boxes say nothing")
	}
}
