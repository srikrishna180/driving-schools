package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The availability page only ever edits your own hours, but the handler
// takes the target from the request body ("instructorId"), falling back to
// the signed-in instructor. Nothing on screen sends it, which is exactly
// the shape of hole the conventions warn about: the guard cannot be the
// absent form field, it has to be the service.
//
// This posts a colleague's id directly, the way anyone with the page open
// and a terminal could.
func TestAnInstructorCannotRewriteSomebodyElsesWeek(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "inst1@inst1.com")

	// The owner's instructor row — a different person to the one signed in.
	var ownerID string
	err := s.db.QueryRow(`SELECT i.id FROM instructors i
	                      JOIN user u ON u.id = i.user_id
	                      WHERE u.email = 'owner@owner.com'`).Scan(&ownerID)
	if err != nil {
		t.Fatalf("finding the owner's instructor row: %v", err)
	}

	var before int
	s.db.QueryRow(`SELECT count(*) FROM availability_templates
	               WHERE instructor_id = ?`, ownerID).Scan(&before)

	form := strings.NewReader(
		"intent=save_week&instructorId=" + ownerID +
			"&working-1=on&start-1=23:00&end-1=23:30&slot-1=30")
	req := httptest.NewRequest("POST", "/availability", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if body := rr.Body.String(); !strings.Contains(body, "only change your own") {
		t.Errorf("expected a refusal, got status %d", rr.Code)
	}

	var after int
	s.db.QueryRow(`SELECT count(*) FROM availability_templates
	               WHERE instructor_id = ?`, ownerID).Scan(&after)
	if after != before {
		t.Errorf("the owner's week changed from %d rows to %d; an instructor "+
			"rewrote a colleague's hours by posting their id", before, after)
	}
}

// The same body posted by an owner is allowed — the guard must not be so
// blunt that it breaks the case it exists to permit.
func TestAnOwnerMaySetAColleaguesWeek(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var otherID string
	err := s.db.QueryRow(`SELECT i.id FROM instructors i
	                      JOIN user u ON u.id = i.user_id
	                      WHERE u.email = 'inst1@inst1.com'`).Scan(&otherID)
	if err != nil {
		t.Fatalf("finding a colleague's instructor row: %v", err)
	}

	form := strings.NewReader(
		"intent=save_week&instructorId=" + otherID +
			"&working-1=on&start-1=09:00&end-1=17:00&slot-1=60")
	req := httptest.NewRequest("POST", "/availability", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("owner saving a colleague's week: %d", rr.Code)
	}
	if body := rr.Body.String(); strings.Contains(body, "only change your own") {
		t.Error("an owner was refused a colleague's schedule")
	}
}
