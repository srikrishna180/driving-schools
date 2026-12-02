package web

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

// A receipt, and the page Stripe returns to.
//
// The receipt stays outside the app shell on purpose: it is made to print,
// and a sidebar and navigation on a printed page are wasted ink. Same
// reasoning the React app used.

type receiptView struct {
	Title      string
	SchoolName string
	Timezone   string

	BookingID  string
	StartTime  string
	EndTime    string
	Minutes    int
	Price      float64
	Status     string
	Instructor string
	Address    string

	ClientName  string
	ClientEmail string

	PaidByCard   float64
	PaidByCredit float64
	Refunded     float64
	IssuedOn     string
}

func (s *Server) handleReceipt(w http.ResponseWriter, r *http.Request) {
	c := customerFrom(r)
	_, schoolName, tz, _ := s.tenant()

	var v receiptView
	var intent sql.NullString
	var email sql.NullString

	// Scoped to the caller's own client row: a receipt names a person, a
	// price and an address. Someone else's answers "not found".
	err := s.db.QueryRow(`
		SELECT b.id, b.start_time, b.end_time, b.price, b.status,
		       COALESCE(i.name, ''), COALESCE(b.service_address, ''),
		       cl.name, cl.email, b.stripe_payment_intent_id,
		       COALESCE((SELECT -sum(amount) FROM account_credits
		                 WHERE source_booking_id = b.id AND amount < 0), 0),
		       COALESCE((SELECT sum(refund_amount) FROM refund_audit_log
		                 WHERE booking_id = b.id), 0)
		FROM bookings b
		JOIN clients cl ON cl.id = b.client_id
		LEFT JOIN instructors i ON i.id = b.instructor_id
		WHERE b.id = ? AND b.client_id = ?`,
		r.PathValue("id"), c.ClientID,
	).Scan(&v.BookingID, &v.StartTime, &v.EndTime, &v.Price, &v.Status,
		&v.Instructor, &v.Address, &v.ClientName, &email, &intent,
		&v.PaidByCredit, &v.Refunded)

	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load that receipt.")
		return
	}

	v.Title = "Receipt — " + schoolName
	v.SchoolName = schoolName
	v.Timezone = tz
	v.ClientEmail = email.String
	v.Minutes = domain.MinutesBetween(v.StartTime, v.EndTime)
	// Whatever was not covered by credit was paid on a card. Derived rather
	// than stored, so it cannot disagree with the ledger.
	v.PaidByCard = round2(v.Price - v.PaidByCredit)
	if v.PaidByCard < 0 {
		v.PaidByCard = 0
	}
	v.IssuedOn = domain.TodayIn(tz, s.now())

	renderNamed(w, r, "receipt", v, http.StatusOK)
}

// handleBookingSuccess is where Stripe sends the customer back to.
//
// It confirms nothing by itself. The webhook is what fulfils a payment —
// this page only reports what the database already says, because a customer
// who closes the tab before the redirect must still get their booking, and
// anyone can navigate here with any id.
func (s *Server) handleBookingSuccess(w http.ResponseWriter, r *http.Request) {
	c := customerFrom(r)
	_, schoolName, tz, _ := s.tenant()

	id := r.URL.Query().Get("booking")
	var v successView
	v.Title = "Payment received — " + schoolName
	v.SchoolName = schoolName

	if id != "" {
		err := s.db.QueryRow(`
			SELECT b.start_time, b.price, COALESCE(i.name, '')
			FROM bookings b
			LEFT JOIN instructors i ON i.id = b.instructor_id
			WHERE b.id = ? AND b.client_id = ?`, id, c.ClientID,
		).Scan(&v.StartTime, &v.Price, &v.Instructor)
		v.Found = err == nil
		v.BookingID = id
	}
	v.Timezone = tz
	s.renderApp(w, r, "booking-success", v, "bookings")
}

type successView struct {
	Title      string
	SchoolName string
	Timezone   string
	BookingID  string
	StartTime  string
	Price      float64
	Instructor string
	// Found says whether the booking has landed yet. Stripe's redirect can
	// beat its own webhook, so "we have your payment and the booking is
	// being written" is a real state the page has to express honestly
	// rather than claiming a confirmation it cannot see.
	Found bool
}
