package web

import (
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
)

// instructorView is one bookable staff member, as the page needs them.
type instructorView struct {
	ID         string
	Name       string
	HourlyRate float64
}

type serviceView struct {
	Name    string
	Minutes int
	Price   float64
}

// bookView is everything the booking page renders. Built entirely in the
// handler so the template has no decisions left to make.
type bookView struct {
	Title       string
	SchoolName  string
	Timezone    string
	Instructors []instructorView
	Services    []serviceView

	InstructorID string
	Minutes      int
	Date         string

	MonthLabel string
	PrevMonth  string
	NextMonth  string
	Weekdays   []string
	Days       []domain.CalendarDay
	Times      []string

	// SignedIn gates the waiting-list offer: notifying somebody needs an
	// address we can prove is theirs, and a typed one would let anyone
	// subscribe a stranger to a stream of emails.
	SignedIn bool
}

var weekdayLabels = []string{"M", "T", "W", "T", "F", "S", "S"}

// handleBook renders the public booking page.
//
// Every piece of state is in the URL — instructor, duration, month, date —
// so the page is linkable, the back button works, and the whole thing
// functions with JavaScript switched off. htmx only makes the updates
// smaller.
func (s *Server) handleBook(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildBookView(r)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load the booking calendar.")
		return
	}
	renderPublic(w, r, "book", view, s.site(r, "", "", ""))
}

// handleSlots renders just the times panel, for a date click.
func (s *Server) handleSlots(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildBookView(r)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load those times.")
		return
	}
	// Named directly rather than through render(): this fragment is the whole
	// response, and a browser following the same link lands on /book instead.
	renderNamed(w, r, "slots", view, http.StatusOK)
}

func (s *Server) buildBookView(r *http.Request) (bookView, error) {
	q := r.URL.Query()
	now := s.now()

	tenantID, schoolName, tz, err := s.tenant()
	if err != nil {
		return bookView{}, err
	}

	people, err := s.bookableInstructors(tenantID)
	if err != nil {
		return bookView{}, err
	}
	if len(people) == 0 {
		return bookView{}, sql.ErrNoRows
	}

	// Requested instructor, else the first — never nothing, so the page
	// always has something to show.
	selected := people[0]
	if want := q.Get("instructor"); want != "" {
		for _, p := range people {
			if p.ID == want {
				selected = p
				break
			}
		}
	}

	services := make([]serviceView, 0, len(s.cfg.Services))
	for _, svc := range s.cfg.Services {
		services = append(services, serviceView{
			Name:    svc.Name,
			Minutes: svc.Minutes,
			Price:   config.PriceForService(svc, selected.HourlyRate),
		})
	}

	minutes := services[0].Minutes
	if v, err := strconv.Atoi(q.Get("minutes")); err == nil {
		// Only a length this school actually sells. An arbitrary number from
		// the query string would price at the hourly rate and quietly sell
		// something nobody offers.
		if _, ok := s.cfg.ServiceByMinutes(v); ok {
			minutes = v
		}
	}

	cal, err := s.calendarFor(tenantID, selected.ID, minutes, q.Get("month"), q.Get("date"), now, tz)
	if err != nil {
		return bookView{}, err
	}

	_, signedIn := s.sessions.FromRequest(r)

	return bookView{
		SignedIn:     signedIn == nil,
		Title:        "Book a " + "lesson" + " — " + schoolName,
		SchoolName:   schoolName,
		Timezone:     tz,
		Instructors:  people,
		Services:     services,
		InstructorID: selected.ID,
		Minutes:      minutes,
		Date:         cal.Date,
		MonthLabel:   cal.MonthLabel,
		PrevMonth:    cal.PrevMonth,
		NextMonth:    cal.NextMonth,
		Weekdays:     weekdayLabels,
		Days:         cal.Days,
		Times:        cal.Times,
	}, nil
}

// calendarPanel is a month grid and, when a day is chosen, its free times.
type calendarPanel struct {
	Date       string
	MonthLabel string
	PrevMonth  string
	NextMonth  string
	Days       []domain.CalendarDay
	Times      []string
}

// calendarFor builds the month grid and slot list for one instructor.
//
// Shared by the booking page and the reschedule page on purpose. CLAUDE.md
// records what happened when a second screen grew its own copy of this
// maths: staff were offered slots in the middle of an instructor's lunch and
// never saw one-off extra hours. All five factors — the working window, a
// confirmed booking, time off, a break, extra hours — are honoured once,
// here.
func (s *Server) calendarFor(tenantID, instructorID string, minutes int,
	month, date string, now time.Time, tz string) (calendarPanel, error) {

	today := domain.TodayIn(tz, now)
	if month == "" {
		if date != "" {
			month = date
		} else {
			month = today
		}
	}
	monthStart := month[:8] + "01"

	avail, err := s.loadAvailability(tenantID, instructorID,
		domain.AddDays(monthStart, -7), domain.AddDays(monthStart, 45))
	if err != nil {
		return calendarPanel{}, err
	}

	opt := domain.SlotOptions{
		Timezone:           tz,
		MinimumNoticeHours: s.cfg.MinimumNoticeHours,
		Now:                now,
		StepMinutes:        s.cfg.SlotStepMinutes,
		BufferMinutes:      s.cfg.TravelBufferMinutes,
		LastBookableDate:   domain.AddDays(today, s.cfg.BookingWindowDays),
	}

	var times []string
	if date != "" {
		times = domain.StartTimesFor(avail, date, minutes, opt)
	}

	return calendarPanel{
		Date:       date,
		MonthLabel: monthLabel(monthStart),
		PrevMonth:  shiftMonth(monthStart, -1),
		NextMonth:  shiftMonth(monthStart, 1),
		Days:       domain.BuildMonthGrid(avail, monthStart, minutes, opt),
		Times:      times,
	}, nil
}

func monthLabel(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return t.Format("January 2006")
}

// shiftMonth moves by whole months from the first of a month. Going via the
// first avoids the trap where adding a month to the 31st lands in the month
// after next.
func shiftMonth(date string, months int) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return t.AddDate(0, months, 0).Format("2006-01-02")
}
