package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

// seedBooking puts one confirmed booking in the database for a customer,
// far enough ahead to be movable, and returns its id.
func seedBooking(t *testing.T, s *Server, customerEmail string, daysAhead int) (id, clientID string) {
	t.Helper()

	var tenantID, instructorID string
	if err := s.db.QueryRow(`SELECT id, tenant_id FROM instructors
	                         WHERE deactivated_at IS NULL LIMIT 1`).Scan(&instructorID, &tenantID); err != nil {
		t.Skipf("no instructor to book with: %v", err)
	}
	if err := s.db.QueryRow(`SELECT c.id FROM clients c
	                         JOIN user u ON u.id = c.user_id
	                         WHERE u.email = ?`, customerEmail).Scan(&clientID); err != nil {
		t.Skipf("no client for %s: %v", customerEmail, err)
	}

	_, _, tz, err := s.tenant()
	if err != nil {
		t.Fatalf("tenant: %v", err)
	}
	day := domain.AddDays(domain.TodayIn(tz, s.now()), daysAhead)
	start := day + "T10:00"
	end := domain.AddMinutes(start, 60)

	id = "resched-test-" + day
	_, err = s.db.Exec(`
		INSERT INTO bookings (id, tenant_id, client_id, instructor_id,
		                      start_time, end_time, price, status)
		VALUES (?, ?, ?, ?, ?, ?, 70, 'confirmed')`,
		id, tenantID, clientID, instructorID, start, end)
	if err != nil {
		t.Fatalf("seeding a booking: %v", err)
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM bookings WHERE id = ?", id) })
	return id, clientID
}

func TestMovingABookingKeepsItsIdentityAndPrice(t *testing.T) {
	// The whole reason this is not cancel-and-rebook: the booking keeps its
	// id, so the link in the customer's inbox still works; its price, so a
	// rate change does not re-bill them; and its payment reference, so a
	// refund can still find the charge.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")
	id, _ := seedBooking(t, s, "user2@user2.com", 20)

	_, _, tz, _ := s.tenant()
	newDay := domain.AddDays(domain.TodayIn(tz, s.now()), 21)
	newStart := newDay + "T11:00"

	r := httptest.NewRequest("POST", "/my-bookings/"+id+"/reschedule",
		strings.NewReader("start="+newStart))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusSeeOther {
		t.Fatalf("got %d, want a redirect: %s", w.Code, w.Body.String())
	}

	var start, end, status string
	var price float64
	if err := s.db.QueryRow(`SELECT start_time, end_time, price, status
	                         FROM bookings WHERE id = ?`, id).
		Scan(&start, &end, &price, &status); err != nil {
		t.Fatalf("the booking lost its id: %v", err)
	}
	if start != newStart {
		t.Errorf("start = %q, want %q", start, newStart)
	}
	if price != 70 {
		t.Errorf("price = %v, want it unchanged at 70", price)
	}
	if status != "confirmed" {
		t.Errorf("status = %q, want it still confirmed", status)
	}
	// The length booked is what was paid for.
	if got := domain.MinutesBetween(start, end); got != 60 {
		t.Errorf("the lesson is now %d minutes, want 60", got)
	}
	// And no cancellation was recorded, because nothing was cancelled.
	var cancels int
	s.db.QueryRow("SELECT count(*) FROM cancellations WHERE booking_id = ?", id).Scan(&cancels)
	if cancels != 0 {
		t.Errorf("moving recorded %d cancellations", cancels)
	}
}

func TestTheLengthComesFromTheBookingNotTheForm(t *testing.T) {
	// A submitted end time would be a way to buy two hours at the price of
	// one. The new end is derived from what was booked.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")
	id, _ := seedBooking(t, s, "user2@user2.com", 22)

	_, _, tz, _ := s.tenant()
	newStart := domain.AddDays(domain.TodayIn(tz, s.now()), 23) + "T11:00"

	r := httptest.NewRequest("POST", "/my-bookings/"+id+"/reschedule",
		strings.NewReader("start="+newStart+"&end="+newStart[:11]+"23:00&minutes=240"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var start, end string
	s.db.QueryRow("SELECT start_time, end_time FROM bookings WHERE id = ?", id).Scan(&start, &end)
	if got := domain.MinutesBetween(start, end); got != 60 {
		t.Errorf("the form bought %d minutes; only 60 were paid for", got)
	}
}

func TestYouCannotMoveSomebodyElsesBooking(t *testing.T) {
	// Scoped to the caller's own client row, and a stranger's booking
	// answers "not found" rather than "forbidden" so the response cannot
	// be used to discover which ids exist.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")
	id, _ := seedBooking(t, s, "user2@user2.com", 24)

	// Point the booking at somebody else.
	var otherClient string
	err := s.db.QueryRow(`SELECT id FROM clients WHERE id != (
	                        SELECT client_id FROM bookings WHERE id = ?) LIMIT 1`, id).Scan(&otherClient)
	if err != nil {
		t.Skip("only one client in the database")
	}
	s.db.Exec("UPDATE bookings SET client_id = ? WHERE id = ?", otherClient, id)

	r := httptest.NewRequest("GET", "/my-bookings/"+id+"/reschedule", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404", w.Code)
	}
}

func TestMovingNeedsTheSameNoticeAsCancelling(t *testing.T) {
	// Otherwise moving a lesson to next year and cancelling it there is a
	// way around the cancellation policy.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")
	id, _ := seedBooking(t, s, "user2@user2.com", 30)

	_, _, tz, _ := s.tenant()
	// Pretend we are a few hours before the lesson.
	start := domain.AddDays(domain.TodayIn(tz, s.now()), 30) + "T10:00"
	s.Now = func() time.Time { return domain.ToInstant(start, tz).Add(-2 * time.Hour) }

	newStart := domain.AddDays(domain.TodayIn(tz, s.now()), 40) + "T11:00"
	r := httptest.NewRequest("POST", "/my-bookings/"+id+"/reschedule",
		strings.NewReader("start="+newStart))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var got string
	s.db.QueryRow("SELECT start_time FROM bookings WHERE id = ?", id).Scan(&got)
	if got != start {
		t.Errorf("the booking moved to %q with two hours' notice", got)
	}
	if !strings.Contains(w.Body.String(), "too late") {
		t.Errorf("the refusal did not say why: %s", w.Body.String())
	}
}
