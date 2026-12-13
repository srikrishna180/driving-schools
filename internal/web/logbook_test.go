package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

// lesson puts one booking of a given status and length in the past.
func lesson(t *testing.T, s *Server, clientEmail, id, start, end, status string) {
	t.Helper()
	var tenantID, instructorID, clientID string
	s.db.QueryRow(`SELECT id, tenant_id FROM instructors WHERE deactivated_at IS NULL LIMIT 1`).
		Scan(&instructorID, &tenantID)
	if err := s.db.QueryRow(`SELECT c.id FROM clients c JOIN user u ON u.id = c.user_id
	                         WHERE u.email = ?`, clientEmail).Scan(&clientID); err != nil {
		t.Fatalf("no client for %s: %v", clientEmail, err)
	}
	_, err := s.db.Exec(`
		INSERT INTO bookings (id, tenant_id, client_id, instructor_id,
		                      start_time, end_time, price, status)
		VALUES (?, ?, ?, ?, ?, ?, 70, ?)`,
		id, tenantID, clientID, instructorID, start, end, status)
	if err != nil {
		t.Fatalf("seeding %s: %v", id, err)
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM bookings WHERE id = ?", id) })
}

// Hours are earned by lessons that happened. Counting a lesson still to
// come, or one that was called off, would tell a learner they have hours
// they cannot claim — and they would find out at the licence counter,
// which is far too late.
func TestOnlyLessonsThatHappenedEarnLogbookHours(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")

	_, _, tz, _ := s.tenant()
	today := domain.TodayIn(tz, s.now())
	past := domain.AddDays(today, -30)
	future := domain.AddDays(today, 30)

	lesson(t, s, "user2@user2.com", "lb-done", past+"T10:00", past+"T11:00", "completed")
	lesson(t, s, "user2@user2.com", "lb-long", past+"T13:00", past+"T14:30", "completed")
	lesson(t, s, "user2@user2.com", "lb-off", past+"T15:00", past+"T16:00", "cancelled")
	lesson(t, s, "user2@user2.com", "lb-soon", future+"T10:00", future+"T11:00", "confirmed")

	// The tracker is off until a learner asks for it, so ask.
	turnOn := httptest.NewRequest("POST", "/my-bookings/logbook",
		strings.NewReader("on=1"))
	turnOn.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	turnOn.AddCookie(cookie)
	h.ServeHTTP(httptest.NewRecorder(), turnOn)

	req := httptest.NewRequest("GET", "/my-bookings", nil)
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	page := rr.Body.String()

	// 1h + 1.5h taught = 2.5h → 7.5 logbook hours. The cancelled lesson
	// and the one still to come must not appear in that.
	if !strings.Contains(page, "7.5") {
		t.Errorf("expected 7.5 logbook hours on the page; cancelled or future "+
			"lessons may be counted.\n%s", extract(page, "Logbook", 220))
	}
	if strings.Contains(page, "10.5") || strings.Contains(page, "12 logbook") {
		t.Error("a cancelled or future lesson earned logbook hours")
	}
}

// Someone with no completed lessons gets no panel at all, rather than a
// row of zeroes telling them they have made no progress.
func TestANewLearnerSeesNoLogbookPanel(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")

	req := httptest.NewRequest("GET", "/my-bookings", nil)
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if strings.Contains(rr.Body.String(), "Logbook hours") {
		t.Error("a learner with no lessons was shown a logbook panel")
	}
}

// extract pulls a window of text around a marker, for a readable failure.
func extract(page, marker string, n int) string {
	i := strings.Index(page, marker)
	if i < 0 {
		return "(no " + marker + " on the page)"
	}
	end := i + n
	if end > len(page) {
		end = len(page)
	}
	return page[i:end]
}

// Off until asked for. The concession applies to somebody working
// towards a licence; a refresher driver or somebody being assessed for
// work is not subject to it, and nothing here can tell them apart. A
// tracker counting hours against a rule you are not under is noise.
func TestTheLogbookTrackerIsOffUntilTheLearnerAsksForIt(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")

	_, _, tz, _ := s.tenant()
	past := domain.AddDays(domain.TodayIn(tz, s.now()), -30)
	lesson(t, s, "user2@user2.com", "lb-quiet", past+"T10:00", past+"T11:00", "completed")

	page := func() string {
		r := httptest.NewRequest("GET", "/my-bookings", nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Body.String()
	}
	toggle := func(on string) {
		r := httptest.NewRequest("POST", "/my-bookings/logbook", strings.NewReader("on="+on))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code >= 400 {
			t.Fatalf("toggling to %q failed: %d", on, w.Code)
		}
	}

	first := page()
	if strings.Contains(first, "Logbook hours") {
		t.Error("the tracker appeared without being asked for")
	}
	if !strings.Contains(first, "Track my logbook hours") {
		t.Error("there is no way to turn it on")
	}

	toggle("1")
	if on := page(); !strings.Contains(on, "Logbook hours") {
		t.Error("asking for the tracker did not produce it")
	}

	toggle("0")
	if off := page(); strings.Contains(off, "Logbook hours") {
		t.Error("the tracker could not be turned off again")
	}
}

// One learner's choice is their own.
func TestTheLogbookChoiceDoesNotLeakBetweenLearners(t *testing.T) {
	s, h := testServer(t)
	_, _, tz, _ := s.tenant()
	past := domain.AddDays(domain.TodayIn(tz, s.now()), -30)

	for _, who := range []string{"user1@user1.com", "user2@user2.com"} {
		lesson(t, s, who, "lb-"+who, past+"T10:00", past+"T11:00", "completed")
	}

	one := signIn(t, s, "user1@user1.com")
	r := httptest.NewRequest("POST", "/my-bookings/logbook", strings.NewReader("on=1"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(one)
	h.ServeHTTP(httptest.NewRecorder(), r)

	other := httptest.NewRequest("GET", "/my-bookings", nil)
	other.AddCookie(signIn(t, s, "user2@user2.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, other)
	if strings.Contains(w.Body.String(), "Logbook hours") {
		t.Error("one learner turning it on turned it on for another")
	}
}
