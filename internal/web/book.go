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
	// Comma-separated; empty means no restriction. See
	// domain.TeachesTransmission.
	Transmissions string
}

type transmissionView struct {
	Value string
	Label string
	Note  string
	On    bool
}

type serviceView struct {
	Name    string
	Minutes int
	Price   float64
	// Description is the owner's optional line under the name. It arrived
	// with the editable catalogue: a school that sells "2 hour lesson" at
	// a discount wants to say so where the choice is made.
	Description string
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

	// The gearbox picker. Empty Transmissions means this school never
	// asks, and the whole strip disappears.
	Transmissions []transmissionView
	Transmission  string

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

	// The gearbox, if this school teaches driving. Only a value the
	// school actually offers: the picker is a set of links, and a link
	// can be edited.
	transmission := q.Get("transmission")
	if !s.cfg.HasTransmission(transmission) {
		transmission = ""
	}
	// Nothing chosen means the first one the school offers, not "any".
	// Most learners want an automatic and the rest know to change it,
	// so starting on neither asks everybody a question that only some
	// of them have — and left unanswered it offered instructors who
	// cannot teach in the car the learner has in mind.
	if transmission == "" && len(s.cfg.Transmissions) > 0 {
		transmission = s.cfg.Transmissions[0].Value
	}

	// Whoever can teach it. An instructor teaches in the car they own, so
	// this decides who can take the booking, not just what gets written
	// on it — offering a manual lesson with someone who drives an
	// automatic wastes the hour and the learner finds out on the kerb.
	if transmission != "" {
		var able []instructorView
		for _, p := range people {
			if domain.TeachesTransmission(p.Transmissions, transmission) {
				able = append(able, p)
			}
		}
		// If nobody is set up for it, fall back to everybody rather than
		// showing an empty page. A school that has not filled this in yet
		// still has to be able to take bookings.
		if len(able) > 0 {
			people = able
		}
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

	transmissions := make([]transmissionView, 0, len(s.cfg.Transmissions))
	for _, t := range s.cfg.Transmissions {
		transmissions = append(transmissions, transmissionView{
			Value: t.Value, Label: t.Label, Note: t.Note,
			On: t.Value == transmission,
		})
	}

	services := make([]serviceView, 0, len(s.school().Services))
	for _, svc := range s.school().Services {
		services = append(services, serviceView{
			Name:        svc.Name,
			Minutes:     svc.Minutes,
			Price:       config.PriceForService(svc, selected.HourlyRate),
			Description: svc.Description,
		})
	}

	minutes := services[0].Minutes
	if v, err := strconv.Atoi(q.Get("minutes")); err == nil {
		// Only a length this school actually sells. An arbitrary number from
		// the query string would price at the hourly rate and quietly sell
		// something nobody offers.
		if _, ok := s.school().ServiceByMinutes(v); ok {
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

		Transmissions: transmissions,
		Transmission:  transmission,
		Date:          cal.Date,
		MonthLabel:    cal.MonthLabel,
		PrevMonth:     cal.PrevMonth,
		NextMonth:     cal.NextMonth,
		Weekdays:      weekdayLabels,
		Days:          cal.Days,
		Times:         cal.Times,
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

	// school(), not cfg: these three are the owner's to change, and
	// reading the compiled-in values here would let the setting save
	// and then do nothing — the worst kind of broken, because the page
	// agrees with you.
	rules := s.school()
	opt := domain.SlotOptions{
		Timezone:           tz,
		MinimumNoticeHours: rules.MinimumNoticeHours,
		Now:                now,
		StepMinutes:        s.cfg.SlotStepMinutes,
		BufferMinutes:      rules.TravelBufferMinutes,
		LastBookableDate:   domain.AddDays(today, rules.BookingWindowDays),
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
