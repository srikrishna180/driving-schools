package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
)

// Taking a booking over the phone.
//
// Half this school's bookings start with someone ringing up. The screen is
// the public booking page with the customer chosen by staff instead of
// signed in, and the payment step replaced by "they'll pay the instructor".
//
// It uses loadAvailability and calendarFor — the same two calls the public
// page makes. CLAUDE.md records why: this screen once had its own copy of
// the availability maths and drifted, offering staff slots in the middle of
// an instructor's lunch and never showing one-off extra hours.

type newBookingView struct {
	Title      string
	SchoolName string
	Staff      Staff
	Nav        string
	Timezone   string

	Instructors []instructorView
	Services    []serviceView
	Clients     []clientRow

	InstructorID string
	Minutes      int
	ClientID     string
	Name         string
	Email        string
	Phone        string
	Address      string

	MonthLabel string
	PrevMonth  string
	NextMonth  string
	Weekdays   []string
	Days       []domain.CalendarDay
	Date       string
	Times      []string

	Price   float64
	Message string
	Error   string
}

func (s *Server) handleNewBooking(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildNewBooking(r, "", "")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load the booking screen.")
		return
	}
	s.renderApp(w, r, "new-booking", view, "bookings")
}

// handleNewBookingSlots re-renders the times panel for a clicked day.
func (s *Server) handleNewBookingSlots(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildNewBooking(r, "", "")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load those times.")
		return
	}
	renderNamed(w, r, "new-booking-times", view, http.StatusOK)
}

func (s *Server) buildNewBooking(r *http.Request, message, errMsg string) (newBookingView, error) {
	st := staffFrom(r)
	q := r.URL.Query()
	_, schoolName, tz, err := s.tenant()
	if err != nil {
		return newBookingView{}, err
	}

	people, err := s.bookableInstructors(st.TenantID)
	if err != nil {
		return newBookingView{}, err
	}

	// An instructor taking a call books themselves. The owner picks.
	selected := people[0]
	want := q.Get("instructor")
	if want == "" && !st.IsOwner() {
		want = st.InstructorID
	}
	for _, p := range people {
		if p.ID == want {
			selected = p
			break
		}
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
		if _, ok := s.school().ServiceByMinutes(v); ok {
			minutes = v
		}
	}

	cal, err := s.calendarFor(st.TenantID, selected.ID, minutes,
		q.Get("month"), q.Get("date"), s.now(), tz)
	if err != nil {
		return newBookingView{}, err
	}

	clients, err := s.listClients(st.TenantID, "")
	if err != nil {
		return newBookingView{}, err
	}

	return newBookingView{
		Title:        "Take a booking",
		SchoolName:   schoolName,
		Staff:        st,
		Nav:          "bookings",
		Timezone:     tz,
		Instructors:  people,
		Services:     services,
		Clients:      clients,
		InstructorID: selected.ID,
		Minutes:      minutes,
		ClientID:     q.Get("client"),
		MonthLabel:   cal.MonthLabel,
		PrevMonth:    cal.PrevMonth,
		NextMonth:    cal.NextMonth,
		Weekdays:     weekdayLabels,
		Days:         cal.Days,
		Date:         cal.Date,
		Times:        cal.Times,
		Price:        s.school().PriceForDuration(minutes, selected.HourlyRate),
		Message:      message,
		Error:        errMsg,
	}, nil
}

func (s *Server) handleCreateBooking(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)

	reject := func(msg string) {
		view, err := s.buildNewBooking(r, "", msg)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, msg)
			return
		}
		renderNamed(w, r, "new-booking", view, http.StatusOK)
	}

	instructorID := r.FormValue("instructor")
	start := strings.TrimSpace(r.FormValue("start"))
	minutes, _ := strconv.Atoi(r.FormValue("minutes"))

	if start == "" || !strings.Contains(start, "T") {
		reject("Pick a time first.")
		return
	}
	// Only a length this school sells: an arbitrary number would price at
	// the hourly rate and quietly sell something nobody offers.
	if _, ok := s.school().ServiceByMinutes(minutes); !ok {
		reject("Pick how long the lesson is.")
		return
	}

	// An instructor may only book their own diary. The owner books anyone.
	if !st.IsOwner() && instructorID != st.InstructorID {
		instructorID = st.InstructorID
	}

	rate, err := s.hourlyRateOf(st.TenantID, instructorID)
	if err != nil {
		reject("That instructor isn't taking bookings.")
		return
	}

	// NEVER from the form. The staff screen is still a client as far as
	// pricing is concerned, and a posted price would be a way to book a
	// two-hour lesson for a dollar.
	price := s.school().PriceForDuration(minutes, rate)

	p := booking.CreateParams{
		TenantID:       st.TenantID,
		InstructorID:   instructorID,
		StartTime:      start,
		EndTime:        domain.AddMinutes(start, minutes),
		Price:          price,
		ServiceAddress: strings.TrimSpace(r.FormValue("address")),
	}

	if id := strings.TrimSpace(r.FormValue("client")); id != "" {
		p.ClientID = id
	} else {
		name := strings.TrimSpace(r.FormValue("name"))
		if name == "" {
			reject("Give the learner's name, or pick an existing one.")
			return
		}
		p.CreateClient = &booking.NewClient{
			Name:  name,
			Email: strings.TrimSpace(r.FormValue("email")),
			Phone: strings.TrimSpace(r.FormValue("phone")),
		}
	}

	res, err := booking.CreateConfirmed(s.db, p)
	if err != nil {
		// The clash check lives inside CreateConfirmed's transaction, so
		// this is where a double-booking is caught rather than prevented
		// by what the calendar happened to show a minute ago.
		reject("That time has just been taken. Pick another.")
		return
	}

	booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
		"booking.created", "Booked by "+st.Name+" over the phone",
		"booking", res.BookingID, s.now())

	// The same confirmation the website sends. A booking taken over the
	// phone used to send nothing at all, so the customer came away with
	// whatever they had written down — no time in writing, no pick-up
	// address, and no way to cancel without ringing back. The lesson is
	// identical whichever side of the counter booked it, so the email is
	// too.
	//
	// Detached and in a goroutine, like every other send here: the booking
	// has committed, and a slow mail provider must not hold up the staff
	// member's screen or fail a lesson that exists.
	if to, name := s.clientContact(res.ClientID); to != "" {
		_, schoolName, _, _ := s.tenant()
		go s.mail.Send(context.WithoutCancel(r.Context()), email.Confirmation(email.Booking{
			ClientName:  name,
			ClientEmail: to,
			SchoolName:  schoolName,
			StartTime:   domain.FormatDateTimeLong(p.StartTime),
			Price:       p.Price,
			Address:     p.ServiceAddress,
			PayOnTheDay: true, // the instructor takes the money on the day
		}, "lesson"))
	}

	http.Redirect(w, r, "/bookings?taken=1", http.StatusSeeOther)
}

// hourlyRateOf reads what one instructor charges.
func (s *Server) hourlyRateOf(tenantID, instructorID string) (float64, error) {
	var rate float64
	err := s.db.QueryRow(`SELECT hourly_rate FROM instructors
	                      WHERE id = ? AND tenant_id = ? AND deactivated_at IS NULL`,
		instructorID, tenantID).Scan(&rate)
	return rate, err
}

// clientContact reads where to write to one learner.
//
// Returns an empty address when there is none: a client taken over the
// phone who never gave an email is a row with a name and a number, and
// that is allowed.
func (s *Server) clientContact(clientID string) (addr, name string) {
	var e, n *string
	s.db.QueryRow(`SELECT email, name FROM clients WHERE id = ?`, clientID).Scan(&e, &n)
	if e != nil {
		addr = strings.TrimSpace(*e)
	}
	if n != nil {
		name = *n
	}
	return addr, name
}
