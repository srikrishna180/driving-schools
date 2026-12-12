package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Google sign-in is for learners. An instructor's access is the keys to
// every learner's contact details and the school's money; that boundary
// should not rest on whoever controls a Google account carrying the same
// address.
func TestAStaffAddressIsNotStaffByAccident(t *testing.T) {
	s, _ := testServer(t)

	staff, err := s.isStaffEmail("owner@owner.com")
	if err != nil {
		t.Fatalf("checking the owner's address: %v", err)
	}
	if !staff {
		t.Error("the owner's address is not recognised as staff, so Google would sign them in")
	}

	learner, err := s.isStaffEmail("user1@user1.com")
	if err != nil {
		t.Fatalf("checking a learner's address: %v", err)
	}
	if learner {
		t.Error("a learner is being treated as staff, so Google sign-in would refuse them")
	}
}

// Somebody who was removed is no longer staff. If they come back as a
// learner there is nothing here to protect, and requireInstructor still
// keeps them out of the staff side.
func TestARemovedInstructorIsNoLongerStaffForThisPurpose(t *testing.T) {
	s, _ := testServer(t)

	var email string
	err := s.db.QueryRow(`SELECT u.email FROM user u JOIN instructors i ON i.user_id = u.id
	                      WHERE i.role != 'owner' LIMIT 1`).Scan(&email)
	if err != nil {
		t.Skip("no non-owner instructor in the fixture")
	}
	if _, err := s.db.Exec(
		`UPDATE instructors SET deactivated_at = '2020-01-01T00:00'
		 WHERE user_id = (SELECT id FROM user WHERE email = ?)`, email); err != nil {
		t.Fatalf("deactivating: %v", err)
	}

	staff, err := s.isStaffEmail(email)
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if staff {
		t.Error("a removed instructor still counts as staff")
	}
}

// The refusal has to say something. Landing back on the login form with
// no explanation reads as a broken button.
func TestTheLoginPageExplainsWhyGoogleRefusedStaff(t *testing.T) {
	_, h := testServer(t)

	r := httptest.NewRequest("GET", "/login?staff=1", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if !strings.Contains(w.Body.String(), "Google sign-in is for") {
		t.Error("the page says nothing about why the sign-in was refused")
	}
	if w.Code != http.StatusOK {
		t.Errorf("got %d, want 200", w.Code)
	}
}
