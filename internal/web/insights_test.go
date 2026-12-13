package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
)

// The page names what every instructor earns the school, so it is the
// owner's alone — the same rule as Settings.
func TestInsightsIsOwnerOnly(t *testing.T) {
	s, h := testServer(t)
	var email string
	if err := s.db.QueryRow(`SELECT u.email FROM user u JOIN instructors i ON i.user_id = u.id
	                         WHERE i.role != 'owner' AND i.deactivated_at IS NULL
	                         LIMIT 1`).Scan(&email); err != nil {
		t.Skip("no non-owner instructor")
	}

	r := httptest.NewRequest("GET", "/insights", nil)
	r.AddCookie(signIn(t, s, email))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != 404 {
		t.Errorf("an instructor got %d from /insights, want 404", w.Code)
	}
}

// A lesson still to come is not a lesson taught. Counting it would make
// every month look better than it was until the day arrived.
func TestOnlyLessonsThatHappenedAreCountedAsTaught(t *testing.T) {
	s, _ := testServer(t)
	tenantID, _, tz, _ := s.tenant()
	today := domain.TodayIn(tz, s.now())

	// Four bookings this month, one of each status.
	day := today[:8] + "05"
	lesson(t, s, "user1@user1.com", "in-done", day+"T09:00", day+"T10:00", "completed")
	lesson(t, s, "user1@user1.com", "in-soon", day+"T11:00", day+"T12:00", "confirmed")
	lesson(t, s, "user1@user1.com", "in-off", day+"T13:00", day+"T14:00", "cancelled")
	lesson(t, s, "user1@user1.com", "in-miss", day+"T15:00", day+"T16:00", "no_show")

	in, err := booking.MonthTo(s.db, tenantID, today)
	if err != nil {
		t.Fatalf("insights: %v", err)
	}

	// Completed and no-show happened; confirmed has not yet, and
	// cancelled never will.
	if in.Taught.Now != 2 {
		t.Errorf("taught = %v, want 2 (completed and no-show only)", in.Taught.Now)
	}
	if in.Cancelled != 1 {
		t.Errorf("cancelled = %d, want 1", in.Cancelled)
	}
	if in.NoShows != 1 {
		t.Errorf("no-shows = %d, want 1", in.NoShows)
	}
}

// Last month is last month. A figure that quietly includes the current
// month twice is worse than no comparison at all.
func TestTheComparisonUsesTheMonthBefore(t *testing.T) {
	s, _ := testServer(t)
	tenantID, _, tz, _ := s.tenant()
	today := domain.TodayIn(tz, s.now())

	// One this month, two in the month before it.
	this := today[:8] + "05"
	lesson(t, s, "user1@user1.com", "now-1", this+"T09:00", this+"T10:00", "completed")

	prev := prevMonthDay(today)
	lesson(t, s, "user1@user1.com", "prev-1", prev+"T09:00", prev+"T10:00", "completed")
	lesson(t, s, "user1@user1.com", "prev-2", prev+"T11:00", prev+"T12:00", "completed")

	in, err := booking.MonthTo(s.db, tenantID, today)
	if err != nil {
		t.Fatalf("insights: %v", err)
	}
	if in.Taught.Now != 1 {
		t.Errorf("this month = %v, want 1", in.Taught.Now)
	}
	if in.Taught.Prev != 2 {
		t.Errorf("last month = %v, want 2", in.Taught.Prev)
	}
	if !in.Taught.Down() {
		t.Error("one against two did not read as a fall")
	}
}

// Dividing by a month that had nothing is how a dashboard prints
// "+Inf%" at somebody.
func TestAFirstMonthSaysSoRatherThanDividingByZero(t *testing.T) {
	c := booking.Comparison{Now: 5, Prev: 0}
	if c.Comparable() {
		t.Error("a month with no predecessor claimed to be comparable")
	}
	if c.Change() != 0 {
		t.Errorf("change against zero = %v, want 0", c.Change())
	}
}

// An hour computed from two julianday values is 0.9999999962747097.
// Printed raw, that is what the owner read on the page.
func TestHoursAreRoundedBeforeTheyAreShown(t *testing.T) {
	s, h := testServer(t)
	tenantID, _, tz, _ := s.tenant()
	today := domain.TodayIn(tz, s.now())
	day := today[:8] + "05"
	lesson(t, s, "user1@user1.com", "hr-1", day+"T09:00", day+"T10:00", "completed")

	if _, err := booking.MonthTo(s.db, tenantID, today); err != nil {
		t.Fatalf("insights: %v", err)
	}

	r := httptest.NewRequest("GET", "/insights", nil)
	r.AddCookie(signIn(t, s, "owner@owner.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	page := w.Body.String()

	if strings.Contains(page, "0.99999") || strings.Contains(page, "9999999") {
		t.Error("a raw float reached the page")
	}
	if strings.Contains(page, "1 lessons") {
		t.Error("the page says \"1 lessons\"")
	}
}

// prevMonthDay is the 5th of the month before the one today is in.
func prevMonthDay(today string) string {
	y, m := today[:4], today[5:7]
	if m == "01" {
		return decrement(y) + "-12-05"
	}
	months := []string{"01", "02", "03", "04", "05", "06",
		"07", "08", "09", "10", "11", "12"}
	for i, mm := range months {
		if mm == m && i > 0 {
			return y + "-" + months[i-1] + "-05"
		}
	}
	return today
}

func decrement(year string) string {
	n := 0
	for _, c := range year {
		n = n*10 + int(c-'0')
	}
	n--
	out := make([]byte, 4)
	for i := 3; i >= 0; i-- {
		out[i] = byte('0' + n%10)
		n /= 10
	}
	return string(out)
}
