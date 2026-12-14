package web

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
)

// Moving a booking.
//
// Deliberately not cancel-and-rebook: booking.Reschedule updates the row in
// place inside the same BEGIN IMMEDIATE clash check, so the booking keeps
// its id, its price and its Stripe reference, and no cancellation fee
// applies. The customer gives the same notice to move as to cancel, or
// moving becomes the way around the policy.
//
// The instructor and the duration are fixed to what was booked. Letting
// someone change those here would be a different lesson at a different
// price wearing the old booking's payment.

type rescheduleView struct {
	Title      string
	SchoolName string
	Timezone   string
	BookingID  string
	Current    string
	Price      float64
	Minutes    int
	Instructor string

	MonthLabel string
	PrevMonth  string
	NextMonth  string
	Weekdays   []string
	Days       []domain.CalendarDay
	Date       string
	Times      []string

	Error string
}

// movable is the booking being moved, with the fields needed to re-offer
// slots for the same instructor and length.
type movable struct {
	ID           string
	TenantID     string
	ClientID     string
	InstructorID string
	Instructor   string
	StartTime    string
	EndTime      string
	Price        float64
	Status       string
}

// loadMovable finds a booking the signed-in customer is allowed to move.
//
// Scoped to the caller's own client row. Someone else's booking answers
// "not found" rather than "forbidden", so the response cannot be used to
// discover which ids exist.
func (s *Server) loadMovable(userID, bookingID string) (movable, error) {
	var b movable
	err := s.db.QueryRow(`
		SELECT b.id, b.tenant_id, b.client_id, b.instructor_id,
		       COALESCE(i.name, ''), b.start_time, b.end_time, b.price, b.status
		FROM bookings b
		JOIN clients c ON c.id = b.client_id
		LEFT JOIN instructors i ON i.id = b.instructor_id
		WHERE b.id = ? AND c.user_id = ?`, bookingID, userID,
	).Scan(&b.ID, &b.TenantID, &b.ClientID, &b.InstructorID, &b.Instructor,
		&b.StartTime, &b.EndTime, &b.Price, &b.Status)
	return b, err
}

func (s *Server) handleReschedulePage(w http.ResponseWriter, r *http.Request) {
	user, err := s.sessions.FromRequest(r)
	if err != nil {
		http.Redirect(w, r, "/login?returnTo="+r.URL.Path, http.StatusSeeOther)
		return
	}

	view, status, err := s.buildRescheduleView(r, user.ID, r.PathValue("id"), "")
	if err != nil {
		http.Error(w, "Not found", status)
		return
	}
	renderPublic(w, r, "reschedule", view, s.site(r, "", "", ""))
}

// handleRescheduleSlots re-renders just the times panel for a clicked day.
func (s *Server) handleRescheduleSlots(w http.ResponseWriter, r *http.Request) {
	user, err := s.sessions.FromRequest(r)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	view, status, err := s.buildRescheduleView(r, user.ID, r.PathValue("id"), "")
	if err != nil {
		http.Error(w, "Not found", status)
		return
	}
	renderNamed(w, r, "reschedule-times", view, http.StatusOK)
}

func (s *Server) buildRescheduleView(r *http.Request, userID, bookingID, errMsg string) (rescheduleView, int, error) {
	b, err := s.loadMovable(userID, bookingID)
	if errors.Is(err, sql.ErrNoRows) {
		return rescheduleView{}, http.StatusNotFound, err
	}
	if err != nil {
		return rescheduleView{}, http.StatusInternalServerError, err
	}

	_, schoolName, tz, err := s.tenant()
	if err != nil {
		return rescheduleView{}, http.StatusInternalServerError, err
	}

	minutes := domain.MinutesBetween(b.StartTime, b.EndTime)
	now := s.now()
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	month := strings.TrimSpace(r.URL.Query().Get("month"))

	cal, err := s.calendarFor(b.TenantID, b.InstructorID, minutes, month, date, now, tz)
	if err != nil {
		return rescheduleView{}, http.StatusInternalServerError, err
	}

	return rescheduleView{
		Title:      "Move your lesson",
		SchoolName: schoolName,
		Timezone:   tz,
		BookingID:  b.ID,
		Current:    b.StartTime,
		Price:      b.Price,
		Minutes:    minutes,
		Instructor: b.Instructor,
		MonthLabel: cal.MonthLabel,
		PrevMonth:  cal.PrevMonth,
		NextMonth:  cal.NextMonth,
		Weekdays:   weekdayLabels,
		Days:       cal.Days,
		Date:       cal.Date,
		Times:      cal.Times,
		Error:      errMsg,
	}, http.StatusOK, nil
}

func (s *Server) handleRescheduleSave(w http.ResponseWriter, r *http.Request) {
	user, err := s.sessions.FromRequest(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	bookingID := r.PathValue("id")
	start := strings.TrimSpace(r.FormValue("start"))

	b, err := s.loadMovable(user.ID, bookingID)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	_, _, tz, err := s.tenant()
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't move that booking.")
		return
	}

	// The new end is derived from the length that was booked, never from
	// the form: a submitted end time is a way to buy two hours at the price
	// of one.
	minutes := domain.MinutesBetween(b.StartTime, b.EndTime)
	if start == "" || !strings.Contains(start, "T") {
		s.rescheduleFailed(w, r, user.ID, bookingID, "That time doesn't look right.")
		return
	}
	end := domain.AddMinutes(start, minutes)

	err = booking.Reschedule(s.db, bookingID, start, end, false, s.now(), tz, s.school().CancellationTiers)
	if err != nil {
		var ce *booking.CancelError
		if errors.As(err, &ce) {
			s.rescheduleFailed(w, r, user.ID, bookingID, ce.Error())
			return
		}
		s.rescheduleFailed(w, r, user.ID, bookingID,
			"That time has just been taken. Please pick another.")
		return
	}

	// Tell them where it went. Without this the move happened only in the
	// database, and the confirmation email they still hold — naming the
	// old time — quietly became wrong, which ends with somebody turning
	// up on the wrong day.
	s.notifyMoved(r.Context(), bookingID, b.StartTime)

	http.Redirect(w, r, "/my-bookings?moved=1", http.StatusSeeOther)
}

// notifyMoved emails the customer their booking's new time.
//
// Read after the move has committed, so the new time is whatever was
// actually stored rather than what we asked for. Never fatal and never
// awaited into the failure path: the booking has already moved, and
// reporting that as a failure would invite the customer to move it
// again.
func (s *Server) notifyMoved(ctx context.Context, bookingID, previousStart string) {
	var clientName, clientEmail, newStart, address, transmission string
	err := s.db.QueryRow(`
		SELECT coalesce(c.name, ''), coalesce(c.email, ''), b.start_time,
		       coalesce(b.service_address, ''), coalesce(b.transmission, '')
		FROM bookings b JOIN clients c ON c.id = b.client_id
		WHERE b.id = ?`, bookingID).
		Scan(&clientName, &clientEmail, &newStart, &address, &transmission)
	if err != nil {
		slog.Error("moved notice: cannot read the booking",
			"booking", bookingID, "err", err)
		return
	}
	if clientEmail == "" {
		return
	}

	_, schoolName, _, err := s.tenant()
	if err != nil {
		slog.Error("moved notice: cannot read the school", "err", err)
		return
	}

	go s.mail.Send(context.WithoutCancel(ctx), email.Moved(email.Booking{
		ClientName:   clientName,
		ClientEmail:  clientEmail,
		SchoolName:   schoolName,
		StartTime:    domain.FormatDateTimeLong(newStart),
		Address:      address,
		Transmission: s.cfg.TransmissionLabel(transmission),
		ManageURL:    s.manageURLFor(clientIDOf(s, bookingID), bookingID),
	}, "lesson", domain.FormatDateTimeLong(previousStart)))
}

// clientIDOf answers which client a booking belongs to, so the manage
// link can be the right one for them.
func clientIDOf(s *Server, bookingID string) string {
	var id string
	s.db.QueryRow(`SELECT client_id FROM bookings WHERE id = ?`, bookingID).Scan(&id)
	return id
}

// rescheduleFailed redraws the page with the reason, rather than dropping
// the customer on an error screen with their booking half-moved.
func (s *Server) rescheduleFailed(w http.ResponseWriter, r *http.Request, userID, bookingID, msg string) {
	view, status, err := s.buildRescheduleView(r, userID, bookingID, msg)
	if err != nil {
		http.Error(w, "Not found", status)
		return
	}
	renderPublic(w, r, "reschedule", view, s.site(r, "", "", ""))
}
