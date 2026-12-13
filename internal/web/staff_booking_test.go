package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

func TestStaffCanTakeABookingOverThePhone(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var instructorID string
	var rate float64
	s.db.QueryRow(`SELECT id, hourly_rate FROM instructors
	               WHERE deactivated_at IS NULL LIMIT 1`).Scan(&instructorID, &rate)
	_, _, tz, _ := s.tenant()
	start := domain.AddDays(domain.TodayIn(tz, s.now()), 9) + "T10:00"

	form := strings.NewReader(
		"instructor=" + instructorID + "&minutes=60&start=" + start +
			"&name=Phone+Caller&phone=0400000000&address=12+Test+St")
	r := httptest.NewRequest("POST", "/bookings/new", form)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusSeeOther {
		t.Fatalf("got %d, want a redirect: %s", w.Code, w.Body.String())
	}

	var price float64
	var address, status string
	err := s.db.QueryRow(`SELECT price, COALESCE(service_address,''), status FROM bookings
	                      WHERE start_time = ? AND instructor_id = ?`, start, instructorID).
		Scan(&price, &address, &status)
	if err != nil {
		t.Fatalf("no booking was created: %v", err)
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM bookings WHERE start_time = ?", start) })

	// Priced from the instructor's rate, not from anything posted.
	if want := s.cfg.PriceForDuration(60, rate); price != want {
		t.Errorf("price = %v, want %v", price, want)
	}
	if address != "12 Test St" {
		t.Errorf("address = %q — a driving school needs to know where to go", address)
	}
	if status != "confirmed" {
		t.Errorf("status = %q", status)
	}
}

func TestAPostedPriceIsIgnored(t *testing.T) {
	// The staff screen is still a client as far as pricing goes. A posted
	// price would be a way to book a two-hour lesson for a dollar.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var instructorID string
	var rate float64
	s.db.QueryRow(`SELECT id, hourly_rate FROM instructors
	               WHERE deactivated_at IS NULL LIMIT 1`).Scan(&instructorID, &rate)
	_, _, tz, _ := s.tenant()
	start := domain.AddDays(domain.TodayIn(tz, s.now()), 10) + "T10:00"

	form := strings.NewReader(
		"instructor=" + instructorID + "&minutes=60&start=" + start +
			"&name=Cheapskate&price=1&amount=1")
	r := httptest.NewRequest("POST", "/bookings/new", form)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	h.ServeHTTP(httptest.NewRecorder(), r)

	var price float64
	s.db.QueryRow("SELECT price FROM bookings WHERE start_time = ?", start).Scan(&price)
	t.Cleanup(func() { s.db.Exec("DELETE FROM bookings WHERE start_time = ?", start) })

	if want := s.cfg.PriceForDuration(60, rate); price != want {
		t.Errorf("price = %v, want %v — the form set the price", price, want)
	}
}

func TestAnUnsoldLessonLengthIsRefused(t *testing.T) {
	// An arbitrary duration would price at the hourly rate and quietly
	// sell something the school does not offer.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var instructorID string
	s.db.QueryRow(`SELECT id FROM instructors WHERE deactivated_at IS NULL LIMIT 1`).Scan(&instructorID)
	_, _, tz, _ := s.tenant()
	start := domain.AddDays(domain.TodayIn(tz, s.now()), 11) + "T10:00"

	form := strings.NewReader("instructor=" + instructorID + "&minutes=37&start=" + start + "&name=Odd")
	r := httptest.NewRequest("POST", "/bookings/new", form)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var n int
	s.db.QueryRow("SELECT count(*) FROM bookings WHERE start_time = ?", start).Scan(&n)
	if n != 0 {
		t.Error("a 37-minute lesson was sold")
	}
	if !strings.Contains(w.Body.String(), "how long") {
		t.Errorf("the refusal did not explain itself: %s", w.Body.String())
	}
}

func TestTheStaffScreenUsesTheSameAvailabilityAsThePublicOne(t *testing.T) {
	// This screen once had its own copy of the availability maths and
	// drifted: staff were offered slots in the middle of an instructor's
	// lunch and never saw one-off extra hours.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var instructorID string
	s.db.QueryRow(`SELECT id FROM instructors WHERE deactivated_at IS NULL LIMIT 1`).Scan(&instructorID)
	_, _, tz, _ := s.tenant()
	date := domain.AddDays(domain.TodayIn(tz, s.now()), 8)

	q := "instructor=" + instructorID + "&minutes=60&date=" + date

	pub := httptest.NewRecorder()
	h.ServeHTTP(pub, httptest.NewRequest("GET", "/slots?"+q, nil))

	staff := httptest.NewRequest("GET", "/bookings/new/slots?"+q, nil)
	staff.AddCookie(cookie)
	stf := httptest.NewRecorder()
	h.ServeHTTP(stf, staff)

	// Compare the two extracted lists, not an extracted time against the
	// other page's raw markup: the pages spell the colon in a start stamp
	// differently, so a literal search for "09:00" missed every time the
	// public page was offering and the test blamed availability for a
	// difference in URL encoding.
	publicSlots := extractSlots(pub.Body.String())
	staffSlots := extractSlots(stf.Body.String())

	has := func(slots []string, want string) bool {
		for _, s := range slots {
			if s == want {
				return true
			}
		}
		return false
	}

	for _, slot := range publicSlots {
		if !has(staffSlots, slot) {
			t.Errorf("the public page offers %s and the staff screen does not", slot)
		}
	}
	for _, slot := range staffSlots {
		if !has(publicSlots, slot) {
			t.Errorf("the staff screen offers %s and the public page does not", slot)
		}
	}
}

// extractSlots pulls the wall-clock start times out of rendered markup.
func extractSlots(body string) []string {
	// The two pages build their links differently: one writes the colon
	// in the start stamp as "%3a", the other leaves it bare. That is a
	// difference in markup, not in what is on offer, and comparing the
	// two without folding it made this test claim the public page had no
	// times at all while it was showing twelve.
	body = strings.NewReplacer("%3a", ":", "%3A", ":").Replace(body)

	var out []string
	for _, part := range strings.Split(body, "T") {
		if len(part) >= 5 && part[2] == ':' {
			clock := part[:5]
			if clock[0] >= '0' && clock[0] <= '2' {
				out = append(out, clock)
			}
		}
	}
	return out
}

// The same page-to-handler seam as the move page, and it was broken the
// same way: the Time dropdown offered a bare clock ("09:00") while the
// handler requires a full wall-clock stamp, so a booking taken over the
// phone was refused no matter which time the owner picked.
//
// The other tests here post a start time built in Go, so they covered the
// handler and never the page. This takes the option value out of the
// rendered HTML and posts exactly that.
func TestATimeOnTheStaffPageIsOneTheHandlerAccepts(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	_, _, tz, _ := s.tenant()

	var value string
	var ok bool
	for d := 7; d <= 21 && !ok; d++ {
		day := domain.AddDays(domain.TodayIn(tz, s.now()), d)
		req := httptest.NewRequest("GET", "/bookings/new?date="+day, nil)
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("rendering the staff booking page for %s: %d", day, rr.Code)
		}
		value, ok = firstOptionValue(rr.Body.String())
	}
	if !ok {
		t.Fatal("the staff page offered no time in a fortnight of working days")
	}
	if !strings.Contains(value, "T") {
		t.Errorf("the staff page offers start=%q, which has no date in it; "+
			"the handler requires a full wall-clock stamp", value)
	}
}

// firstOptionValue pulls the first <option> value out of the Time dropdown.
func firstOptionValue(html string) (string, bool) {
	i := strings.Index(html, `name="start"`)
	if i < 0 {
		return "", false
	}
	rest := html[i:]
	const marker = `<option value="`
	j := strings.Index(rest, marker)
	if j < 0 {
		return "", false
	}
	rest = rest[j+len(marker):]
	k := strings.Index(rest, `"`)
	if k < 0 {
		return "", false
	}
	return rest[:k], true
}

// Taking a booking redirected to /bookings?taken=1 and nothing read the
// flag, so the owner landed back on the list with no confirmation and no
// way to tell whether the call had actually booked anything.
func TestTakingABookingSaysSo(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	req := httptest.NewRequest("GET", "/bookings?taken=1", nil)
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("loading the bookings list: %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Booking taken") {
		t.Error("the list said nothing after a booking was taken")
	}

	// And it must not appear on an ordinary visit.
	plain := httptest.NewRequest("GET", "/bookings", nil)
	plain.AddCookie(cookie)
	pr := httptest.NewRecorder()
	h.ServeHTTP(pr, plain)
	if strings.Contains(pr.Body.String(), "Booking taken") {
		t.Error("the confirmation shows on a plain visit to the list")
	}
}
