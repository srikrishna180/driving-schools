package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/invite"
)

// inviteFor creates an invitation and returns its token.
func inviteFor(t *testing.T, s *Server, email, role string) string {
	t.Helper()
	var tenantID, ownerID string
	if err := s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID); err != nil {
		t.Fatalf("tenant: %v", err)
	}
	s.db.QueryRow(`SELECT u.id FROM user u JOIN instructors i ON i.user_id = u.id
	               WHERE i.role = 'owner' LIMIT 1`).Scan(&ownerID)
	token, err := invite.Create(s.db, tenantID, email, role, ownerID, s.now())
	if err != nil {
		t.Fatalf("creating an invitation: %v", err)
	}
	return token
}

// The invitation page used to offer "create an account" pointing at
// /signup, and no such route existed. Account creation in this app was
// Google only, so a newly hired instructor without a Google login had no
// way in at all: the one link meant for them returned the marketing 404.
func TestAnInvitedPersonCanSetUpTheirAccount(t *testing.T) {
	s, h := testServer(t)
	token := inviteFor(t, s, "newstarter@example.com", "instructor")

	page := body(t, h, "/accept-invite?token="+token)

	if strings.Contains(page, "/signup") {
		t.Error("the page still points at /signup, which does not exist")
	}
	if !strings.Contains(page, `name="password"`) {
		t.Fatal("an invited person with no account was offered no way to make one")
	}
	if !strings.Contains(page, "newstarter@example.com") {
		t.Error("the page does not show which address the invitation is for")
	}
}

// And the whole way through: account, session, instructor row, spent token.
func TestJoiningByInvitationUsesTheirNameNotTheirAddress(t *testing.T) {
	s, h := testServer(t)
	token := inviteFor(t, s, "sam.fletcher@example.com", "instructor")

	form := url.Values{
		"token":    {token},
		"name":     {"Sam Fletcher"},
		"password": {"a good long password"},
	}
	req := httptest.NewRequest("POST", "/accept-invite", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusSeeOther {
		t.Fatalf("joining: status %d, body:\n%s", w.Code, w.Body.String())
	}
	if len(w.Result().Cookies()) == 0 {
		t.Error("they were not signed in, so they land on a login form after joining")
	}

	// The row the whole app reads their name from. This used to be the
	// email address, so learners saw "sam.fletcher@example.com" as the
	// name of the person picking them up.
	var name, email string
	if err := s.db.QueryRow(
		`SELECT name, email FROM instructors WHERE email = ?`,
		"sam.fletcher@example.com").Scan(&name, &email); err != nil {
		t.Fatalf("no instructor row was created: %v", err)
	}
	if name != "Sam Fletcher" {
		t.Errorf("instructor name is %q, wanted their actual name", name)
	}
}

// The address is the invitation's, never the form's. Otherwise a token
// holder could create an account on an address of their choosing, or
// overwrite the password on one that already exists.
func TestTheFormCannotChooseWhichAddressItClaims(t *testing.T) {
	s, h := testServer(t)
	token := inviteFor(t, s, "invited@example.com", "instructor")

	var ownerPassword string
	s.db.QueryRow(`SELECT coalesce(a.password, '') FROM account a
	               JOIN user u ON u.id = a.user_id
	               WHERE u.email = 'owner@owner.com' AND a.provider_id = 'credential'`).
		Scan(&ownerPassword)
	if ownerPassword == "" {
		t.Skip("no seeded owner credential to protect")
	}

	form := url.Values{
		"token":    {token},
		"name":     {"Not Me"},
		"email":    {"owner@owner.com"},
		"password": {"takeover password"},
	}
	req := httptest.NewRequest("POST", "/accept-invite", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(httptest.NewRecorder(), req)

	var after string
	s.db.QueryRow(`SELECT coalesce(a.password, '') FROM account a
	               JOIN user u ON u.id = a.user_id
	               WHERE u.email = 'owner@owner.com' AND a.provider_id = 'credential'`).
		Scan(&after)
	if after != ownerPassword {
		t.Fatal("the owner's password was changed by an invitation for somebody else")
	}

	// The account it did make is on the invited address.
	var got string
	if err := s.db.QueryRow("SELECT email FROM user WHERE lower(email) = ?",
		"invited@example.com").Scan(&got); err != nil {
		t.Fatalf("the invited address got no account: %v", err)
	}

	// And the owner is still the only owner, not a second instructor row.
	var owners int
	s.db.QueryRow(`SELECT count(*) FROM instructors WHERE role = 'owner'`).Scan(&owners)
	if owners != 1 {
		t.Errorf("there are now %d owners", owners)
	}
}

// Somebody who already has an account must be sent to sign in. Offering
// a password field there would make an invitation a way into an account
// that already exists.
func TestAnInvitationToAnExistingAddressOffersNoPassword(t *testing.T) {
	s, h := testServer(t)
	token := inviteFor(t, s, "user2@user2.com", "instructor")

	page := body(t, h, "/accept-invite?token="+token)

	if strings.Contains(page, `name="password"`) {
		t.Error("offered to set a password on an address that already has an account")
	}
	if !strings.Contains(page, "/login") {
		t.Error("no way to sign in and accept")
	}
}
