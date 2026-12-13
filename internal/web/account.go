package web

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

// Customer is a signed-in person who books, as opposed to staff.
type Customer struct {
	auth.User
	ClientID string
	TenantID string
	Phone    string
	Address  string
	// ShowLogbook is this learner's own choice, off until they make it.
	ShowLogbook bool
}

const customerKey ctxKey = 1

func customerFrom(r *http.Request) Customer {
	v, _ := r.Context().Value(customerKey).(Customer)
	return v
}

// requireCustomer gates the account pages.
//
// Staff hitting a customer route are sent to their dashboard, and vice
// versa, so nobody ends up looking at the wrong navigation over their own
// account.
func (s *Server) requireCustomer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := s.sessions.FromRequest(r)
		if err != nil {
			hx.SeeOther(w, r, "/login?returnTo="+r.URL.Path)
			return
		}

		var isStaff int
		s.db.QueryRow(`SELECT count(*) FROM instructors
		               WHERE user_id = ? AND deactivated_at IS NULL`, user.ID).Scan(&isStaff)
		if isStaff > 0 {
			hx.SeeOther(w, r, "/dashboard")
			return
		}

		c, err := s.customerFor(user)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "Couldn't load your account.")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), customerKey, c)))
	}
}

// customerFor finds or creates the client row behind a signed-in user.
//
// Somebody who signed up but has not booked yet has no client row. Creating
// one here rather than telling them to go and make a booking first is the
// difference between an account page that works and one that apologises.
func (s *Server) customerFor(user auth.User) (Customer, error) {
	c := Customer{User: user}

	tenantID, _, _, err := s.tenant()
	if err != nil {
		return c, err
	}
	c.TenantID = tenantID

	var phone, address sql.NullString
	var showLogbook int
	err = s.db.QueryRow(`
		SELECT id, coalesce(phone, ''), coalesce(address, ''), show_logbook
		FROM clients WHERE tenant_id = ? AND user_id = ?`,
		tenantID, user.ID,
	).Scan(&c.ClientID, &phone, &address, &showLogbook)

	if errors.Is(err, sql.ErrNoRows) {
		c.ClientID = domain.NewID()
		_, err = s.db.Exec(`
			INSERT INTO clients (id, tenant_id, user_id, name, email)
			VALUES (?, ?, ?, ?, ?)`,
			c.ClientID, tenantID, user.ID, user.Name, user.Email)
		return c, err
	}
	if err != nil {
		return c, err
	}

	c.Phone, c.Address = phone.String, address.String
	c.ShowLogbook = showLogbook == 1
	return c, nil
}

type accountBooking struct {
	ID        string
	StartTime string
	EndTime   string
	Price     float64
	Status    string
	Address   string
	// CanCancel is false once the appointment has passed; a booking that
	// has happened cannot be called off.
	CanCancel bool
}

type accountView struct {
	Title      string
	SchoolName string
	Customer   Customer
	Nav        string

	Upcoming []accountBooking
	Past     []accountBooking
	Credit   float64
	Policy   string

	// The same card staff get on Settings. Changing your own password
	// is identical whoever you are, so there is nothing role-specific
	// here worth a second implementation.
	Password passwordCard

	NeedsAddress bool
	Message      string
	Error        string
	// Moved is set by the redirect after a successful reschedule, so the
	// confirmation survives the redirect that stops a refresh re-posting.
	Moved bool

	// Where this learner stands against the logbook concession. Zero
	// Multiplier on the rule means the panel never renders.
	// Conversion is set only on the hop straight after a booking was
	// made with credit; empty on every other visit to this page.
	Conversion conversionView

	// LogbookOffered is whether this deployment has a concession at
	// all; LogbookOn is whether this learner wants to see it.
	LogbookOffered bool
	LogbookOn      bool

	Logbook     domain.LogbookProgress
	LogbookRule domain.LogbookRule
}

func (s *Server) handleMyBookings(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildAccountView(r, "bookings")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load your bookings.")
		return
	}
	view.Moved = r.URL.Query().Get("moved") == "1"

	// Set only by the redirect that follows a booking paid with
	// credit, so it fires once and cannot be reached by reloading the
	// list.
	if id := r.URL.Query().Get("booked"); id != "" {
		view.Conversion = s.conversion(r, "booking_made",
			s.tracking.AdsBookingLabel, id, 0)
	}
	s.renderApp(w, r, "my-bookings", view, "bookings")
}

func (s *Server) handleMyAccount(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildAccountView(r, "account")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load your account.")
		return
	}
	s.renderApp(w, r, "my-account", view, "account")
}

// handleSaveDetails stores a phone number and address once, so a returning
// customer confirms rather than retypes at checkout. Retyping a saved
// address is what people abandon over.
func (s *Server) handleSaveDetails(w http.ResponseWriter, r *http.Request) {
	c := customerFrom(r)

	phone := strings.TrimSpace(r.FormValue("phone"))
	address := strings.TrimSpace(r.FormValue("address"))

	view, err := s.buildAccountView(r, "account")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load your account.")
		return
	}

	if phone != "" && countDigits(phone) < 8 {
		view.Error = "That phone number doesn't look right."
		renderNamed(w, r, "details-form", view, http.StatusUnprocessableEntity)
		return
	}

	if _, err := s.db.Exec(
		"UPDATE clients SET phone = ?, address = ? WHERE id = ?",
		nullIfEmpty(phone), nullIfEmpty(truncate(address, 400)), c.ClientID,
	); err != nil {
		view.Error = "Couldn't save your details just now."
		renderNamed(w, r, "details-form", view, http.StatusInternalServerError)
		return
	}

	view.Customer.Phone, view.Customer.Address = phone, address
	view.Message = "Saved."
	renderNamed(w, r, "details-form", view, http.StatusOK)
}

func (s *Server) buildAccountView(r *http.Request, nav string) (accountView, error) {
	c := customerFrom(r)
	_, schoolName, tz, err := s.tenant()
	if err != nil {
		return accountView{}, err
	}

	view := accountView{
		Title:      "Your " + "lessons",
		SchoolName: schoolName,
		Customer:   c,
		Nav:        nav,
		// Always: the instructor drives to the learner, so there is no
		// version of this school that does not need an address.
		NeedsAddress: true,
		Password:     s.passwordCardFor(c.User.ID, c.User.Email),
	}

	view.Credit, _ = booking.AvailableBalance(s.db, c.TenantID, c.ClientID)

	policy, _, err := booking.LoadPolicy(s.db, c.TenantID, s.school().CancellationTiers)
	if err == nil {
		view.Policy = domain.DescribePolicy(policy)
	}

	rows, err := s.db.Query(`
		SELECT id, start_time, end_time, price, status, coalesce(service_address, '')
		FROM bookings WHERE client_id = ? ORDER BY start_time DESC`, c.ClientID)
	if err != nil {
		return view, err
	}
	defer rows.Close()

	now := s.now()
	var taughtMinutes int
	for rows.Next() {
		var b accountBooking
		if err := rows.Scan(&b.ID, &b.StartTime, &b.EndTime, &b.Price,
			&b.Status, &b.Address); err != nil {
			return view, err
		}
		past := domain.IsPast(b.StartTime, tz, now)
		b.CanCancel = b.Status == "confirmed" && !past

		// Logbook hours are earned by lessons that happened. A lesson
		// still to come has not been taught, and a cancelled one never
		// was — counting either would tell a learner they have hours
		// they cannot claim, which is worse than not counting at all,
		// because they would find out at the licence counter.
		if b.Status == "completed" || (past && b.Status == "confirmed") {
			taughtMinutes += domain.MinutesBetween(b.StartTime, b.EndTime)
		}

		if past || b.Status != "confirmed" {
			view.Past = append(view.Past, b)
		} else {
			view.Upcoming = append(view.Upcoming, b)
		}
	}
	if err := rows.Err(); err != nil {
		return view, err
	}

	// Shown only to a learner who asked for it. The concession applies
	// to somebody working towards a licence; a refresher driver or
	// somebody being assessed for work is not subject to it, and there
	// is no way to tell them apart from here — so they choose.
	if c.ShowLogbook {
		view.LogbookRule = s.cfg.Logbook
		view.Logbook = domain.Logbook(s.cfg.Logbook, taughtMinutes)
	}
	view.LogbookOffered = !s.cfg.Logbook.Off()
	view.LogbookOn = c.ShowLogbook
	return view, nil
}

// handleCancelOwnBooking lets a customer call off their own booking.
//
// The cancellation policy applies — they accepted it when they booked — so
// this credits rather than refunding the card.
func (s *Server) handleCancelOwnBooking(w http.ResponseWriter, r *http.Request) {
	c := customerFrom(r)
	bookingID := r.PathValue("id")
	_, _, tz, _ := s.tenant()

	// Theirs, or nobody's business. Checked here because a posted id is
	// not evidence of anything.
	var owner string
	err := s.db.QueryRow("SELECT client_id FROM bookings WHERE id = ?", bookingID).Scan(&owner)
	if err != nil || owner != c.ClientID {
		fail(w, r, http.StatusNotFound, "Booking not found.")
		return
	}

	var cancelledStart string
	s.db.QueryRow("SELECT start_time FROM bookings WHERE id = ?", bookingID).Scan(&cancelledStart)

	view, _ := s.buildAccountView(r, "bookings")

	out, err := booking.CancelAsClient(s.db, bookingID, s.now(), tz, s.school().CancellationTiers)
	if err != nil {
		view.Error = err.Error()
		renderNamed(w, r, "my-bookings", view, http.StatusConflict)
		return
	}

	booking.Log(s.db, c.TenantID, booking.ActorCustomer, c.Name,
		"booking.cancelled",
		"Cancelled "+domain.FormatDateTime(cancelledStart)+feeNote(out.FeeAmount),
		"booking", bookingID, s.now())

	s.afterCancellation(r.Context(), bookingID, out)

	// Rebuilt after the cancellation so the balance and the lists are the
	// ones that now exist, not the ones from before.
	view, _ = s.buildAccountView(r, "bookings")
	if out.FeeAmount > 0 {
		view.Message = money(out.Credited) + " credited to your account, after a " +
			money(out.FeeAmount) + " cancellation fee."
	} else {
		view.Message = money(out.Credited) + " credited to your account in full."
	}
	renderNamed(w, r, "my-bookings", view, http.StatusOK)
}

func countDigits(s string) int {
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// feeNote describes what a cancellation cost, for the audit line.
func feeNote(fee float64) string {
	if fee <= 0 {
		return " — no fee"
	}
	return " — " + money(fee) + " fee"
}

// handleLogbookToggle turns the logbook tracker on or off for this
// learner.
//
// Their own row and nothing else: the client comes from the session, so
// there is no id in the form to tamper with.
func (s *Server) handleLogbookToggle(w http.ResponseWriter, r *http.Request) {
	c := customerFrom(r)
	on := 0
	if r.FormValue("on") == "1" {
		on = 1
	}
	if _, err := s.db.Exec(
		`UPDATE clients SET show_logbook = ? WHERE id = ? AND tenant_id = ?`,
		on, c.ClientID, c.TenantID); err != nil {
		slog.Error("could not save a logbook preference", "err", err)
	}
	hx.SeeOther(w, r, "/my-bookings")
}
