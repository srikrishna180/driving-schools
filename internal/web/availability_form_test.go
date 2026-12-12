package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// The working week was rebuilt as a labelled grid. The names it posts are
// the contract with the handler, and a renamed field would fail silently —
// the day would simply stop being saved, with no error anywhere.
func TestTheWorkingWeekStillPostsEveryFieldTheHandlerReads(t *testing.T) {
	s, h := testServer(t)
	r := httptest.NewRequest("GET", "/availability", nil)
	r.AddCookie(signIn(t, s, "owner@owner.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("availability returned %d", w.Code)
	}
	body := w.Body.String()

	for day := 0; day < 7; day++ {
		for _, name := range []string{
			"working-%d", "start-%d", "end-%d", "slot-%d",
			"break-%d", "break-start-%d", "break-end-%d",
		} {
			field := fmt.Sprintf(`name="`+name+`"`, day)
			if !strings.Contains(body, field) {
				t.Errorf("day %d is missing %s", day, field)
			}
		}
	}
}

// Saving the week still has to work through the new markup, and a day left
// unticked has to end up with no hours rather than its old ones.
func TestSavingTheWeekThroughTheNewMarkup(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	form := url.Values{}
	for day := 0; day < 7; day++ {
		form.Set(fmt.Sprintf("start-%d", day), "08:00")
		form.Set(fmt.Sprintf("end-%d", day), "16:00")
		form.Set(fmt.Sprintf("slot-%d", day), "60")
	}
	form.Set("intent", "save_week")
	// Monday only.
	form.Set("working-1", "on")

	req := httptest.NewRequest("POST", "/availability", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("saving the week returned %d: %s", w.Code, w.Body.String())
	}

	var days int
	if err := s.db.QueryRow(`SELECT count(*) FROM availability_templates
	                         WHERE instructor_id = (SELECT id FROM instructors
	                           WHERE email = 'owner@owner.com')`).Scan(&days); err != nil {
		t.Fatalf("counting the saved week: %v", err)
	}
	if days != 1 {
		t.Errorf("saved %d days, want 1: an unticked day should have no row at all", days)
	}

	var start, end string
	s.db.QueryRow(`SELECT start_time, end_time FROM availability_templates
	               WHERE day_of_week = 1 AND instructor_id =
	                 (SELECT id FROM instructors WHERE email = 'owner@owner.com')`).
		Scan(&start, &end)
	if start != "08:00" || end != "16:00" {
		t.Errorf("Monday saved as %s–%s, want 08:00–16:00", start, end)
	}
}

// Every time field on this screen is a <select> of quarter hours, not a
// native <input type="time">. The handler parses "HH:MM" either way, so
// the thing that would break silently is an option list that does not
// contain the value already saved — the field would quietly render as
// unset and save as empty on the next submit.
func TestTheTimePickerCanShowAnHourThatIsAlreadySaved(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	form := url.Values{}
	form.Set("intent", "save_week")
	form.Set("working-2", "on")
	form.Set("start-2", "06:45")
	form.Set("end-2", "21:30")
	form.Set("slot-2", "60")
	form.Set("break-2", "on")
	form.Set("break-start-2", "12:15")
	form.Set("break-end-2", "13:00")
	for day := 0; day < 7; day++ {
		if day == 2 {
			continue
		}
		form.Set(fmt.Sprintf("start-%d", day), "09:00")
		form.Set(fmt.Sprintf("end-%d", day), "17:00")
		form.Set(fmt.Sprintf("slot-%d", day), "60")
	}
	req := httptest.NewRequest("POST", "/availability", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	h.ServeHTTP(httptest.NewRecorder(), req)

	r := httptest.NewRequest("GET", "/availability", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if strings.Contains(body, `type="time"`) {
		t.Error("a native time input is still on the page")
	}
	for _, want := range []string{"06:45", "21:30", "12:15", "13:00"} {
		if !strings.Contains(body, `value="`+want+`" selected`) {
			t.Errorf("%s is saved but not selected in its picker", want)
		}
	}
}
