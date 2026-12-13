package web

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// The owner creates a working sign-in, with no email round trip.
func TestTheOwnerCreatesAnInstructorLoginThatWorks(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	w := postSettings(t, h, owner, url.Values{
		"intent":   {"add_staff"},
		"name":     {"Nadia Rahman"},
		"email":    {"nadia@example.com"},
		"password": {"a-good-password"},
	})
	if w.Code >= 400 {
		t.Fatalf("creating the login failed: %d %s", w.Code, w.Body.String())
	}

	var role string
	var deactivated *string
	err := s.db.QueryRow(`SELECT i.role, i.deactivated_at FROM instructors i
	                      JOIN user u ON u.id = i.user_id
	                      WHERE lower(u.email) = 'nadia@example.com'`).Scan(&role, &deactivated)
	if err != nil {
		t.Fatalf("no instructor row: %v", err)
	}
	if role != "instructor" {
		t.Errorf("role is %q, want instructor", role)
	}
	if deactivated != nil {
		t.Error("the new instructor was created already removed")
	}

	// And the password actually signs them in.
	if c := signIn(t, s, "nadia@example.com"); c == nil {
		t.Fatal("could not sign in as the new instructor")
	}
}

// One person is staff or a learner, not both. Attaching an instructor row
// to a learner's account would start redirecting their own account pages
// to the staff dashboard, putting their bookings out of their reach.
func TestAnInstructorLoginCannotBeMadeOnALearnersAddress(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	var learner string
	err := s.db.QueryRow(`SELECT u.email FROM user u
	                      WHERE NOT EXISTS (SELECT 1 FROM instructors i WHERE i.user_id = u.id)
	                      LIMIT 1`).Scan(&learner)
	if err != nil {
		t.Skip("no learner account in the fixture")
	}

	w := postSettings(t, h, owner, url.Values{
		"intent":   {"add_staff"},
		"name":     {"Impostor"},
		"email":    {learner},
		"password": {"a-good-password"},
	})
	if w.Code < 400 {
		t.Fatalf("a learner's address was accepted as a staff login: %d", w.Code)
	}

	var n int
	s.db.QueryRow(`SELECT count(*) FROM instructors i JOIN user u ON u.id = i.user_id
	               WHERE lower(u.email) = lower(?)`, learner).Scan(&n)
	if n != 0 {
		t.Error("a learner was turned into staff")
	}
}

// Twice on the same address is a mistake, not a second instructor.
func TestTheSameAddressCannotBeStaffTwice(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	form := url.Values{
		"intent": {"add_staff"}, "name": {"Nadia Rahman"},
		"email": {"nadia@example.com"}, "password": {"a-good-password"},
	}
	if w := postSettings(t, h, owner, form); w.Code >= 400 {
		t.Fatalf("first create failed: %d", w.Code)
	}
	if w := postSettings(t, h, owner, form); w.Code < 400 {
		t.Error("the same address was added to the team twice")
	}

	var n int
	s.db.QueryRow(`SELECT count(*) FROM instructors i JOIN user u ON u.id = i.user_id
	               WHERE lower(u.email) = 'nadia@example.com'`).Scan(&n)
	if n != 1 {
		t.Errorf("%d instructor rows for one address", n)
	}
}

// Only the owner. An instructor who could add staff could add themselves
// an owner account.
func TestAnInstructorCannotCreateLogins(t *testing.T) {
	s, h := testServer(t)
	var email string
	if err := s.db.QueryRow(`SELECT u.email FROM user u JOIN instructors i ON i.user_id = u.id
	                         WHERE i.role != 'owner' AND i.deactivated_at IS NULL
	                         LIMIT 1`).Scan(&email); err != nil {
		t.Skip("no non-owner instructor")
	}

	w := postSettings(t, h, signIn(t, s, email), url.Values{
		"intent": {"add_staff"}, "name": {"Theirs"},
		"email": {"theirs@example.com"}, "password": {"a-good-password"},
	})
	if w.Code < 300 {
		t.Errorf("an instructor created a staff login: %d", w.Code)
	}

	var n int
	s.db.QueryRow(`SELECT count(*) FROM user WHERE lower(email) = 'theirs@example.com'`).Scan(&n)
	if n != 0 {
		t.Error("an account was created by somebody who is not the owner")
	}
}

// A half-made account is worse than none: it occupies the address, can
// sign in, and reaches nothing.
func TestAShortPasswordLeavesNoAccountBehind(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	w := postSettings(t, h, owner, url.Values{
		"intent": {"add_staff"}, "name": {"Nadia"},
		"email": {"nadia@example.com"}, "password": {"short"},
	})
	if w.Code < 400 {
		t.Fatalf("a five-character password was accepted: %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "8 characters") {
		t.Error("the refusal does not say what is wrong with it")
	}

	var n int
	s.db.QueryRow(`SELECT count(*) FROM user WHERE lower(email) = 'nadia@example.com'`).Scan(&n)
	if n != 0 {
		t.Error("a user row survived a rejected creation")
	}
}

// The invite flow is gone, and its routes with it. A forgotten handler
// still serving /accept-invite would be a second, unguarded way onto the
// team.
func TestTheInviteFlowIsGone(t *testing.T) {
	_, h := testServer(t)
	for _, path := range []string{"/team", "/accept-invite", "/accept-invite?token=x"} {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Errorf("%s answered %d, want 404", path, w.Code)
		}
	}
}

// The two halves of the rule meet here: an instructor the owner just
// created cannot come back in through the learner door. Google verifies
// the address, but an instructor's access is every learner's contact
// details and the school's money, and that boundary must not rest on
// whoever controls a Google account on the same address.
func TestAnInstructorCreatedHereCannotArriveAsALearner(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	if w := postSettings(t, h, owner, url.Values{
		"intent": {"add_staff"}, "name": {"Nadia Rahman"},
		"email": {"nadia@example.com"}, "password": {"a-good-password"},
	}); w.Code >= 400 {
		t.Fatalf("creating the login failed: %d", w.Code)
	}

	staff, err := s.isStaffEmail("nadia@example.com")
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if !staff {
		t.Error("a brand new instructor is not recognised as staff, so Google would let them in")
	}
}

// The owner creates these logins, so the owner can rescue one.
func TestTheOwnerCanResetAnInstructorsPassword(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	if w := postSettings(t, h, owner, url.Values{
		"intent": {"add_staff"}, "name": {"Nadia Rahman"},
		"email": {"nadia@example.com"}, "password": {"first-password"},
	}); w.Code >= 400 {
		t.Fatalf("creating the login failed: %d", w.Code)
	}

	// A session they hold before the reset.
	before := signIn(t, s, "nadia@example.com")

	var id string
	s.db.QueryRow(`SELECT i.id FROM instructors i JOIN user u ON u.id = i.user_id
	               WHERE lower(u.email) = 'nadia@example.com'`).Scan(&id)

	if w := postSettings(t, h, owner, url.Values{
		"intent": {"reset_staff_password"}, "instructor": {id},
		"password": {"second-password"},
	}); w.Code >= 400 {
		t.Fatalf("the reset failed: %d %s", w.Code, w.Body.String())
	}

	// Their old session is gone — if the reason for resetting is that
	// somebody else has the device, leaving it alive makes the reset
	// pointless.
	r := httptest.NewRequest("GET", "/dashboard", nil)
	r.AddCookie(before)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code == 200 {
		t.Error("the instructor's existing session survived a password reset")
	}
}

// An instructor cannot reset anybody's password, their own colleagues'
// least of all.
func TestAnInstructorCannotResetPasswords(t *testing.T) {
	s, h := testServer(t)
	var email, ownerID string
	if err := s.db.QueryRow(`SELECT u.email FROM user u JOIN instructors i ON i.user_id = u.id
	                         WHERE i.role != 'owner' AND i.deactivated_at IS NULL
	                         LIMIT 1`).Scan(&email); err != nil {
		t.Skip("no non-owner instructor")
	}
	s.db.QueryRow(`SELECT id FROM instructors WHERE role = 'owner' LIMIT 1`).Scan(&ownerID)

	w := postSettings(t, h, signIn(t, s, email), url.Values{
		"intent": {"reset_staff_password"}, "instructor": {ownerID},
		"password": {"taking-over-now"},
	})
	if w.Code < 300 {
		t.Errorf("an instructor reset the owner's password: %d", w.Code)
	}
	// And the owner can still get in.
	if c := signIn(t, s, "owner@owner.com"); c == nil {
		t.Fatal("the owner's password was changed")
	}
}

// Somebody else's record answers "not found", never "forbidden", so the
// response cannot be used to probe which ids exist.
func TestResettingAnUnknownInstructorSaysNotFound(t *testing.T) {
	s, h := testServer(t)
	w := postSettings(t, h, signIn(t, s, "owner@owner.com"), url.Values{
		"intent": {"reset_staff_password"}, "instructor": {"i_nonexistent"},
		"password": {"a-good-password"},
	})
	if w.Code < 400 {
		t.Fatalf("an unknown instructor id was accepted: %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Not found") {
		t.Error("the refusal names something other than not-found")
	}
}

// A page nothing links to is a page that does not exist. Changing your
// own password cannot be the one thing a person has to be told a URL
// for, so Settings is in an instructor's navigation too.
func TestAnInstructorCanReachSettingsFromTheNavigation(t *testing.T) {
	s, h := testServer(t)
	var email string
	if err := s.db.QueryRow(`SELECT u.email FROM user u JOIN instructors i ON i.user_id = u.id
	                         WHERE i.role != 'owner' AND i.deactivated_at IS NULL
	                         LIMIT 1`).Scan(&email); err != nil {
		t.Skip("no non-owner instructor")
	}

	r := httptest.NewRequest("GET", "/dashboard", nil)
	r.AddCookie(signIn(t, s, email))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("dashboard: %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `href="/settings"`) {
		t.Error("an instructor has no link to the page holding their password")
	}
	// And the owner-only sections stay off their navigation.
	for _, gone := range []string{`href="/clients"`, `href="/activity"`, `href="/catalogue"`} {
		if strings.Contains(w.Body.String(), gone) {
			t.Errorf("%s reached an instructor's navigation", gone)
		}
	}
}
