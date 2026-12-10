package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func clientOf(t *testing.T, s *Server, email string) string {
	t.Helper()
	var id string
	if err := s.db.QueryRow(`SELECT c.id FROM clients c JOIN user u ON u.id = c.user_id
	                         WHERE u.email = ?`, email).Scan(&id); err != nil {
		t.Skipf("no client for %s: %v", email, err)
	}
	return id
}

func TestALearnersHistoryAndNotesRender(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, clientID := seedBooking(t, s, "user2@user2.com", -5) // in the past

	// Write a note on it.
	note := httptest.NewRequest("POST", "/bookings/"+id+"/note",
		strings.NewReader("note=Worked+on+roundabouts"))
	note.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	note.AddCookie(cookie)
	nw := httptest.NewRecorder()
	h.ServeHTTP(nw, note)
	if nw.Code != http.StatusOK {
		t.Fatalf("saving a note got %d: %s", nw.Code, nw.Body.String())
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM booking_notes WHERE booking_id = ?", id) })

	r := httptest.NewRequest("GET", "/clients/"+clientID, nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Worked on roundabouts") {
		t.Error("the note is not on the learner's page")
	}
}

func TestSavingANoteTwiceEditsRatherThanAppends(t *testing.T) {
	// One note per appointment, so "the note for this visit" is
	// unambiguous. The unique index is what makes that true.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, _ := seedBooking(t, s, "user2@user2.com", -6)
	t.Cleanup(func() { s.db.Exec("DELETE FROM booking_notes WHERE booking_id = ?", id) })

	for _, body := range []string{"first", "second"} {
		r := httptest.NewRequest("POST", "/bookings/"+id+"/note",
			strings.NewReader("note="+body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}

	var n int
	var body string
	s.db.QueryRow("SELECT count(*), COALESCE(max(body),'') FROM booking_notes WHERE booking_id = ?", id).
		Scan(&n, &body)
	if n != 1 {
		t.Errorf("%d notes for one lesson, want 1", n)
	}
	if body != "second" {
		t.Errorf("body = %q, want the edit to have stuck", body)
	}
}

func TestClearingANoteRemovesIt(t *testing.T) {
	// An empty note row would read as "seen, nothing to say", which is a
	// different claim from never having written one.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, _ := seedBooking(t, s, "user2@user2.com", -7)

	for _, body := range []string{"something", ""} {
		r := httptest.NewRequest("POST", "/bookings/"+id+"/note",
			strings.NewReader("note="+body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}

	var n int
	s.db.QueryRow("SELECT count(*) FROM booking_notes WHERE booking_id = ?", id).Scan(&n)
	if n != 0 {
		t.Errorf("%d notes remain after clearing", n)
	}
}

func TestAnInstructorCannotWriteOnSomebodyElsesLesson(t *testing.T) {
	// Checked in the handler, not by hiding the textarea.
	s, h := testServer(t)

	var email string
	err := s.db.QueryRow(`SELECT u.email FROM user u
	                      JOIN instructors i ON i.user_id = u.id
	                      WHERE i.role != 'owner' AND i.deactivated_at IS NULL LIMIT 1`).Scan(&email)
	if err != nil {
		t.Skip("no non-owner instructor")
	}
	cookie := signIn(t, s, email)
	id, _ := seedBooking(t, s, "user2@user2.com", -8)

	// Point the lesson at a different instructor.
	var other string
	if err := s.db.QueryRow(`SELECT i.id FROM instructors i JOIN user u ON u.id = i.user_id
	                         WHERE u.email != ? AND i.deactivated_at IS NULL LIMIT 1`, email).
		Scan(&other); err != nil {
		t.Skip("only one instructor")
	}
	s.db.Exec("UPDATE bookings SET instructor_id = ? WHERE id = ?", other, id)

	r := httptest.NewRequest("POST", "/bookings/"+id+"/note", strings.NewReader("note=nope"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var n int
	s.db.QueryRow("SELECT count(*) FROM booking_notes WHERE booking_id = ?", id).Scan(&n)
	if n != 0 {
		t.Error("an instructor wrote a note on a colleague's lesson")
	}
}

func TestNotesNeverReachACustomerFacingPage(t *testing.T) {
	// booking_notes is staff-only, always. Clinical shorthand read by the
	// person it is about is how you get a complaint.
	s, h := testServer(t)
	staffCookie := signIn(t, s, "owner@owner.com")
	id, _ := seedBooking(t, s, "user2@user2.com", -9)
	t.Cleanup(func() { s.db.Exec("DELETE FROM booking_notes WHERE booking_id = ?", id) })

	secret := "NOTE-VISIBLE-TO-STAFF-ONLY"
	w := httptest.NewRequest("POST", "/bookings/"+id+"/note", strings.NewReader("note="+secret))
	w.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w.AddCookie(staffCookie)
	h.ServeHTTP(httptest.NewRecorder(), w)

	customer := signIn(t, s, "user2@user2.com")
	for _, path := range []string{"/my-bookings", "/my-account"} {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(customer)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("%s leaked a lesson note to the customer", path)
		}
	}
}
