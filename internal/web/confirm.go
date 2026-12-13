package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/guest"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

type confirmView struct {
	Title      string
	SchoolName string
	Timezone   string

	InstructorID   string
	InstructorName string
	Minutes        int
	Start          string
	End            string
	Price          float64
	NeedsAddress   bool
	// What gearbox was asked for, and what to call it on screen. Empty
	// when the school does not ask.
	Transmission      string
	TransmissionLabel string

	// Set once a payment has been opened.
	ClientSecret string
	// Reaching the card form, which is the top of the paying funnel.
	// The step before booking_paid. As an Ads
	// conversion it is mostly noise, so it only reaches Google if the
	// deployment sets a label for it.
	Conversion     conversionView
	PublishableKey string

	Name, Email, Phone, Address string
	Error                       string

	// Set for a signed-in customer. A guest never sees any of this:
	// credit belongs to an account, and there is no way to prove an email
	// address at booking time.
	SignedIn     bool
	Credit       float64
	CreditToUse  float64
	DueNow       float64
	SavedDetails bool
	ClientID     string
}

// handleConfirm shows what is about to be booked and collects details.
//
// The price shown here is derived server-side from the service and the
// instructor's rate. It is never read from the request — a hidden price
// field was exploitable in an earlier version of this app, and the form
// deliberately carries only *which* lesson was chosen.
func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildConfirmView(r)
	if err != nil {
		fail(w, r, http.StatusBadRequest, "That booking link isn't valid any more.")
		return
	}
	renderPublic(w, r, "confirm", view, s.site(r, "", "", ""))
}

func (s *Server) buildConfirmView(r *http.Request) (confirmView, error) {
	q := r.URL.Query()
	_, schoolName, tz, err := s.tenant()
	if err != nil {
		return confirmView{}, err
	}

	start := q.Get("start")

	// Only a gearbox this school offers. The booking page builds this
	// link, but a link can be edited, and an unknown value would be
	// stored on the booking and printed in the confirmation email.
	transmission := q.Get("transmission")
	if !s.cfg.HasTransmission(transmission) {
		transmission = ""
	}

	minutes, _ := strconv.Atoi(q.Get("minutes"))
	svc, ok := s.school().ServiceByMinutes(minutes)
	if !ok || start == "" {
		return confirmView{}, errBadRequest
	}

	var name, teaches string
	var rate float64
	err = s.db.QueryRow(`
		SELECT name, hourly_rate, COALESCE(transmissions, '') FROM instructors
		WHERE id = ? AND takes_bookings = 1 AND deactivated_at IS NULL`,
		q.Get("instructor"),
	).Scan(&name, &rate, &teaches)
	if err != nil {
		return confirmView{}, errBadRequest
	}

	// The booking page only offers instructors who teach the chosen
	// gearbox, but it gets there by a link, and a link can be edited.
	// Checked here as well so a hand-made URL cannot book a manual lesson
	// with someone who drives an automatic — the sort of mistake nobody
	// notices until the car turns up.
	if !domain.TeachesTransmission(teaches, transmission) {
		return confirmView{}, errBadRequest
	}

	view := confirmView{
		Title:             "Confirm your " + "lesson",
		SchoolName:        schoolName,
		Timezone:          tz,
		Transmission:      transmission,
		TransmissionLabel: s.cfg.TransmissionLabel(transmission),
		InstructorID:      q.Get("instructor"),
		InstructorName:    name,
		Minutes:           minutes,
		Start:             start,
		End:               domain.AddMinutes(start, minutes),
		Price:             config.PriceForService(svc, rate),
		// Always required: the instructor collects the learner, so a
		// booking without an address is one nobody can turn up to.
		NeedsAddress:   true,
		PublishableKey: s.stripeKey,
	}

	// A signed-in customer spends credit before cash, and their saved
	// details are shown as one line to confirm rather than a form to
	// retype — retyping a saved address is what people abandon over.
	if user, err := s.sessions.FromRequest(r); err == nil {
		if c, err := s.customerFor(user); err == nil {
			view.SignedIn = true
			view.ClientID = c.ClientID
			view.Name, view.Email = user.Name, user.Email
			view.Phone, view.Address = c.Phone, c.Address
			view.SavedDetails = c.Phone != "" && (!view.NeedsAddress || c.Address != "")

			view.Credit, _ = booking.AvailableBalance(s.db, c.TenantID, c.ClientID)
			view.CreditToUse = view.Credit
			if view.CreditToUse > view.Price {
				view.CreditToUse = view.Price
			}
		}
	}
	view.DueNow = round2(view.Price - view.CreditToUse)

	return view, nil
}

// round2 keeps money arithmetic to cents. Subtracting floats leaves values
// like 34.999999999999996, and a payment of that is a Stripe error.
func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// handlePay validates the details and opens a payment.
//
// Nothing is booked here. The slot is only taken once Stripe confirms the
// money arrived, which is what stops an abandoned checkout holding a slot
// nobody paid for.
func (s *Server) handlePay(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildConfirmView(r)
	if err != nil {
		fail(w, r, http.StatusBadRequest, "That booking link isn't valid any more.")
		return
	}

	view.Name, view.Email = r.FormValue("name"), r.FormValue("email")
	view.Phone, view.Address = r.FormValue("phone"), r.FormValue("address")

	details, err := guest.ParseDetails(view.Name, view.Email, view.Phone, view.Address)
	if err != nil {
		view.Error = err.Error()
		renderNamed(w, r, "confirm-form", view, http.StatusUnprocessableEntity)
		return
	}
	if view.NeedsAddress && details.Address == "" {
		view.Error = "We need to know where to collect you."
		renderNamed(w, r, "confirm-form", view, http.StatusUnprocessableEntity)
		return
	}

	// Still free? Checked before taking money, though the booking insert
	// re-checks inside its transaction — this one is to avoid charging
	// someone for a slot that went while they typed.
	if !s.slotIsFree(view.InstructorID, view.Start, view.End) {
		view.Error = "Sorry — that time was just taken. Please pick another."
		renderNamed(w, r, "confirm-form", view, http.StatusConflict)
		return
	}

	// Credit covers the whole price: book it now, with no payment at all.
	// Sending someone to a card form for $0.00 is the kind of thing that
	// makes people abandon a booking they had already paid for.
	if view.SignedIn && view.DueNow <= 0 {
		s.bookWithCredit(w, r, view, details)
		return
	}

	if s.stripe == nil {
		// Payments aren't configured. Say so rather than rendering a card
		// form that cannot work — the failure is ours, not theirs.
		view.Error = "Card payment isn't available right now. Please call us to book."
		renderNamed(w, r, "confirm-form", view, http.StatusServiceUnavailable)
		return
	}

	// Charge only what credit does not cover.
	intent, err := s.stripe.CreateIntent(r.Context(), view.DueNow, s.cfg.Currency,
		map[string]string{
			// Everything fulfilment needs, carried by Stripe rather than a
			// session: the webhook arrives as a fresh request from their
			// servers with no cookie attached.
			"instructorId": view.InstructorID,
			"startTime":    view.Start,
			"endTime":      view.End,
			"minutes":      strconv.Itoa(view.Minutes),
			"guestName":    details.Name,
			"guestEmail":   details.Email,
			"guestPhone":   details.Phone,
			"address":      details.Address,
			"clientId":     view.ClientID,
			"creditUsed":   strconv.FormatFloat(view.CreditToUse, 'f', 2, 64),
			"transmission": view.Transmission,
		})
	if err != nil {
		slog.Error("could not open a payment", "err", err)
		view.Error = paymentOpenFailed(err)
		renderNamed(w, r, "confirm-form", view, http.StatusBadGateway)
		return
	}

	view.ClientSecret = intent.ClientSecret
	view.Conversion = s.conversion(r, "booking_started",
		s.tracking.AdsStartedLabel, intent.ID, view.Price)
	renderNamed(w, r, "confirm-pay", view, http.StatusOK)
}

// slotIsFree is an early courtesy check, not the guard. The real one is the
// clash check inside CreateConfirmed's transaction.
func (s *Server) slotIsFree(instructorID, start, end string) bool {
	var n int
	err := s.db.QueryRow(`
		SELECT count(*) FROM bookings
		WHERE instructor_id = ? AND status = 'confirmed'
		  AND start_time < ? AND end_time > ?`,
		instructorID, end, start).Scan(&n)
	return err == nil && n == 0
}

var errBadRequest = &badRequest{}

type badRequest struct{}

func (*badRequest) Error() string { return "bad request" }

var _ = strings.TrimSpace

// bookWithCredit takes a booking paid for entirely from the customer's
// balance. No Stripe round trip, so the booking is made here rather than in
// the webhook — there is no webhook coming.
func (s *Server) bookWithCredit(w http.ResponseWriter, r *http.Request,
	view confirmView, details guest.Details) {

	tenantID, schoolName, _, err := s.tenant()
	if err != nil {
		view.Error = "Couldn't complete your booking just now."
		renderNamed(w, r, "confirm-form", view, http.StatusInternalServerError)
		return
	}

	made, err := booking.CreateConfirmed(s.db, booking.CreateParams{
		TenantID:       tenantID,
		InstructorID:   view.InstructorID,
		ClientID:       view.ClientID,
		StartTime:      view.Start,
		EndTime:        view.End,
		Price:          view.Price,
		CreditApplied:  view.CreditToUse,
		ServiceAddress: details.Address,
		Transmission:   view.Transmission,
	})
	if err != nil {
		if errors.Is(err, booking.ErrSlotUnavailable) {
			view.Error = "Sorry — that time was just taken. Please pick another."
			renderNamed(w, r, "confirm-form", view, http.StatusConflict)
			return
		}
		if errors.Is(err, booking.ErrCreditSpent) {
			// Two tabs, or a double-click: the balance this page was
			// built from has gone on another booking since. Nothing is
			// wrong with the lesson, so say what happened rather than
			// "couldn't complete", which reads as a fault and loses the
			// sale.
			view.Error = "Your account credit has already been used on " +
				"another booking. Reload this page to see what's left."
			renderNamed(w, r, "confirm-form", view, http.StatusConflict)
			return
		}
		slog.Error("credit booking failed", "err", err)
		view.Error = "Couldn't complete your booking just now."
		renderNamed(w, r, "confirm-form", view, http.StatusInternalServerError)
		return
	}

	go s.mail.Send(context.WithoutCancel(r.Context()), email.Confirmation(email.Booking{
		ClientName:   details.Name,
		ClientEmail:  details.Email,
		SchoolName:   schoolName,
		StartTime:    domain.FormatDateTimeLong(view.Start),
		Price:        view.Price,
		Address:      details.Address,
		Transmission: view.TransmissionLabel,
	}, "lesson"))

	// Carries the booking so the page it lands on can report the
	// conversion once, against an id Google can de-duplicate on. A
	// booking paid with credit took no new money, so it is reported as
	// a booking made and not as a sale.
	hx.SeeOther(w, r, "/my-bookings?booked="+made.BookingID)
}

// bookWithCreditJSON is the same booking as bookWithCredit, for the API.
//
// Shares CreateConfirmed rather than reimplementing it: that function is
// the only place a confirmed booking may be created, because it runs the
// clash check and the insert inside one BEGIN IMMEDIATE transaction. A
// second insert path would reintroduce the double-booking race whatever
// the response format.
func (s *Server) bookWithCreditJSON(r *http.Request, view confirmView,
	details guest.Details) (string, error) {

	tenantID, schoolName, _, err := s.tenant()
	if err != nil {
		return "", err
	}

	made, err := booking.CreateConfirmed(s.db, booking.CreateParams{
		TenantID:       tenantID,
		InstructorID:   view.InstructorID,
		ClientID:       view.ClientID,
		StartTime:      view.Start,
		EndTime:        view.End,
		Price:          view.Price,
		CreditApplied:  view.CreditToUse,
		ServiceAddress: details.Address,
		Transmission:   view.Transmission,
	})
	if err != nil {
		return "", err
	}

	// Detached and never awaited into a failure path: a booking that
	// committed must not be reported as failed because an email bounced.
	go s.mail.Send(context.WithoutCancel(r.Context()), email.Confirmation(email.Booking{
		ClientName:   details.Name,
		ClientEmail:  details.Email,
		SchoolName:   schoolName,
		StartTime:    domain.FormatDateTimeLong(view.Start),
		Price:        view.Price,
		Address:      details.Address,
		Transmission: view.TransmissionLabel,
	}, "lesson"))

	return made.BookingID, nil
}
