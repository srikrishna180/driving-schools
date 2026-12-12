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

// "Lessons taken" counted every past row, cancellations and no-shows
// included, so a learner who had booked five lessons and attended three was
// told they had taken five. That figure gets quoted back at you.
func TestLessonsTakenExcludesWhatNeverHappened(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, clientID := seedBooking(t, s, "user2@user2.com", -5)
	s.db.Exec(`UPDATE bookings SET status = 'completed' WHERE id = ?`, id)

	var tenantID, instructorID string
	s.db.QueryRow(`SELECT tenant_id, instructor_id FROM bookings WHERE id = ?`, id).
		Scan(&tenantID, &instructorID)
	for _, dead := range []struct{ id, status string }{
		{"gone-cancelled", "cancelled"},
		{"gone-noshow", "no_show"},
	} {
		if _, err := s.db.Exec(`
			INSERT INTO bookings (id, tenant_id, client_id, instructor_id,
			                      start_time, end_time, price, status)
			VALUES (?, ?, ?, ?, '2020-01-01T10:00', '2020-01-01T11:00', 70, ?)`,
			dead.id, tenantID, clientID, instructorID, dead.status); err != nil {
			t.Fatalf("seeding %s: %v", dead.status, err)
		}
		t.Cleanup(func() { s.db.Exec("DELETE FROM bookings WHERE id = ?", dead.id) })
	}

	r := httptest.NewRequest("GET", "/clients/"+clientID, nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if !strings.Contains(body, "3 lessons") {
		t.Fatalf("expected all three past lessons in the history")
	}
	taken := strings.Index(body, "Lessons taken")
	if taken < 0 {
		t.Fatal("no lessons-taken figure on the page")
	}
	figure := body[taken : taken+400]
	if !strings.Contains(figure, ">1<") {
		t.Errorf("lessons taken is not 1: a cancellation and a no-show are not lessons taken\n%s", figure)
	}
}

// A cancelled lesson gets no note box: nothing happened to write about, and
// an empty textarea on every cancellation buries the notes that exist.
func TestACancelledLessonOffersNoNote(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, clientID := seedBooking(t, s, "user2@user2.com", -3)
	s.db.Exec(`UPDATE bookings SET status = 'cancelled' WHERE id = ?`, id)

	r := httptest.NewRequest("GET", "/clients/"+clientID, nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if strings.Contains(body, `id="note-`+id+`"`) {
		t.Error("a cancelled lesson is offering a lesson note box")
	}
	if !strings.Contains(body, "this lesson did not run") {
		t.Error("a cancelled lesson says nothing about why it has no note")
	}
}

// The note's timestamp is a SQLite CURRENT_TIMESTAMP — "2026-12-12
// 01:35:59" — and was rendered raw, which put a log line under every note.
func TestANotesTimestampIsADateNotALogLine(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, clientID := seedBooking(t, s, "user2@user2.com", -4)
	s.db.Exec(`UPDATE bookings SET status = 'completed' WHERE id = ?`, id)

	note := httptest.NewRequest("POST", "/bookings/"+id+"/note",
		strings.NewReader("note=Hill+starts+next+time"))
	note.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	note.AddCookie(cookie)
	h.ServeHTTP(httptest.NewRecorder(), note)
	t.Cleanup(func() { s.db.Exec("DELETE FROM booking_notes WHERE booking_id = ?", id) })

	r := httptest.NewRequest("GET", "/clients/"+clientID, nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var stamp string
	s.db.QueryRow(`SELECT created_at FROM booking_notes WHERE booking_id = ?`, id).Scan(&stamp)
	if stamp == "" {
		t.Fatal("the note was not written")
	}
	if strings.Contains(w.Body.String(), stamp) {
		t.Errorf("the raw stamp %q is on the page; it should be a formatted date", stamp)
	}
}
