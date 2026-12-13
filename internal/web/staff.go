package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

// bookingRow is one line of the bookings list.
type bookingRow struct {
	ID             string
	StartTime      string
	EndTime        string
	Price          float64
	Status         string
	ClientName     string
	InstructorName string
	ServiceAddress string
	// Which gearbox was booked, already turned into what a person reads.
	// The instructor needs it: it decides which car they bring.
	Transmission string
	// Mine says whether the viewer may act on this row. The listing and the
	// actions behind it use the same rule, so a button is never shown that
	// the action would then refuse — and, more importantly, never hidden
	// while the action would still accept it.
	Mine bool

	// Refundable is what is left on the card after any earlier refund.
	// Zero means there is nothing to offer: paid with credit, taken by
	// hand, or already returned in full.
	Refundable float64
}

type staffView struct {
	Stats      []dashStat
	TodayLabel string
	Title      string
	SchoolName string
	Staff      Staff
	Nav        string
	Query      string
	Rows       []bookingRow
	Today      []bookingRow
	Message    string
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, schoolName, tz, _ := s.tenant()
	today := domain.TodayIn(tz, s.now())

	rows, err := s.listBookings(st, "", today, today)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load today's schedule.")
		return
	}

	stats := s.dashboardStats(st, today)

	s.renderApp(w, r, "dashboard", staffView{
		Title:      "Dashboard",
		SchoolName: schoolName,
		Staff:      st,
		Nav:        "dashboard",
		Today:      rows,
		Stats:      stats,
		TodayLabel: domain.FormatDateLong(today),
	}, "dashboard")
}

func (s *Server) handleBookings(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, schoolName, _, _ := s.tenant()
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	rows, err := s.listBookings(st, q, "", "")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load the bookings.")
		return
	}

	view := staffView{
		Title:      "Bookings",
		SchoolName: schoolName,
		Staff:      st,
		Nav:        "bookings",
		Query:      q,
		Rows:       rows,
	}

	// Taking a booking redirected here with ?taken=1 and nothing read it,
	// so the owner was dropped back on the list with no word either way
	// and had to go hunting down the rows to see whether it had worked.
	if r.URL.Query().Get("taken") != "" {
		view.Message = "Booking taken. The learner has been emailed the details."
	}

	// Same reason, and it matters more here: a refund moves real money
	// and the list looks identical afterwards, so without this the
	// owner cannot tell a refund that worked from one that did not.
	if v := r.URL.Query().Get("refunded"); v != "" {
		if amount, err := strconv.ParseFloat(v, 64); err == nil && amount > 0 {
			view.Message = "Refunded " + money(amount) +
				" to the card. It usually reaches them in 5 to 10 days."
		} else {
			view.Message = "Refunded to the card."
		}
	}

	// A search types into the list, so only the list is swapped. The URL is
	// pushed so the result stays linkable and the back button works.
	if hx.IsPartial(r) && hx.Target(r) == "booking-list" {
		renderNamed(w, r, "booking-list", view, http.StatusOK)
		return
	}
	s.renderApp(w, r, "bookings", view, "bookings")
}

// handleBookingAction performs one action on one booking.
func (s *Server) handleBookingAction(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	bookingID := r.PathValue("id")
	intent := r.FormValue("intent")

	err := s.applyBookingAction(r.Context(), st, bookingID, intent)
	if errors.Is(err, errUnknownAction) {
		fail(w, r, http.StatusBadRequest, "Unknown action.")
		return
	}
	if err != nil {
		// A refusal the customer-facing staff member should read, not a
		// stack trace. htmx 4 swaps error responses, so this has to be a
		// usable fragment.
		fail(w, r, http.StatusConflict, err.Error())
		return
	}

	// Re-render the whole list: a cancellation changes credit and status,
	// and patching one row in place would leave the rest stale.
	hx.Trigger(w, "booking:changed")
	s.handleBookings(w, r)
}

// errUnknownAction separates "no such action" from a refusal, so each
// transport can answer with the status its callers expect.
var errUnknownAction = errors.New("unknown action")

// applyBookingAction is what a staff member can do to a booking.
//
// It lives apart from the handler because there are two transports over
// it now — the web form and the phone app — and the permission check and
// the audit line must not be something either one can forget. guard is
// inside every branch, so an id posted by an instructor for a colleague's
// booking answers "not found" whichever door it came through.
func (s *Server) applyBookingAction(ctx context.Context, st Staff, bookingID, intent string) error {
	_, _, tz, _ := s.tenant()

	var err error
	switch intent {
	case "complete":
		err = s.completeBooking(st, bookingID)
	case "no_show":
		err = s.guard(st, bookingID, func() error {
			out, e := booking.MarkNoShow(s.db, bookingID, s.now(), tz, s.school().CancellationTiers)
			if e == nil {
				s.afterCancellation(ctx, bookingID, out)
			}
			return e
		})
	case "cancel_school":
		err = s.guard(st, bookingID, func() error {
			out, e := booking.CancelAsSchool(s.db, bookingID, actorFor(st), "", s.now(), tz, s.school().CancellationTiers)
			if e == nil {
				s.afterCancellation(ctx, bookingID, out)
			}
			return e
		})
	case "cancel_unreachable":
		err = s.guard(st, bookingID, func() error {
			// The ordinary school-cancellation path, with a reason, so the
			// email says *why* rather than only that it happened.
			out, e := booking.CancelAsSchool(s.db, bookingID, actorFor(st),
				"we can't get to that address", s.now(), tz, s.school().CancellationTiers)
			if e == nil {
				s.afterCancellation(ctx, bookingID, out)
			}
			return e
		})
	case "cancel_client":
		err = s.guard(st, bookingID, func() error {
			out, e := booking.CancelAsClient(s.db, bookingID, s.now(), tz, s.school().CancellationTiers)
			if e == nil {
				s.afterCancellation(ctx, bookingID, out)
			}
			return e
		})
	default:
		return errUnknownAction
	}
	if err != nil {
		return err
	}

	// After the action has committed, never before: an audit line for
	// something that did not happen is worse than a missing one.
	booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
		"booking."+intent, intent+" by "+st.Name, "booking", bookingID, s.now())
	return nil
}

// actorFor maps a staff role onto who the ledger records as cancelling.
func actorFor(st Staff) booking.Actor {
	if st.IsOwner() {
		return booking.ByAdmin
	}
	return booking.ByInstructor
}

// guard refuses an action on a booking this person may not touch.
//
// The listing already scopes an instructor to their own bookings, but that
// is presentation. Without this check a posted id would let an instructor
// cancel a colleague's booking, or mark it a no-show and charge that
// customer a fee. Someone else's booking answers "not found", never
// "forbidden", so the response cannot be used to probe which ids exist.
func (s *Server) guard(st Staff, bookingID string, do func() error) error {
	var tenantID, instructorID string
	err := s.db.QueryRow(
		"SELECT tenant_id, instructor_id FROM bookings WHERE id = ?", bookingID,
	).Scan(&tenantID, &instructorID)

	if err != nil || tenantID != st.TenantID || (!st.IsOwner() && instructorID != st.InstructorID) {
		return booking.ErrBookingNotFound
	}
	return do()
}

func (s *Server) completeBooking(st Staff, bookingID string) error {
	return s.guard(st, bookingID, func() error {
		res, err := s.db.Exec(
			"UPDATE bookings SET status = 'completed' WHERE id = ? AND status = 'confirmed'",
			bookingID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return booking.ErrNotConfirmed
		}
		return nil
	})
}

// listBookings reads what this person may see.
//
// Owners see the school's bookings; instructors see only their own. The
// optional date range is what the dashboard uses for "today".
func (s *Server) listBookings(st Staff, q, fromDate, toDate string) ([]bookingRow, error) {
	sql := `
		SELECT b.id, b.start_time, b.end_time, b.price, b.status,
		       CASE WHEN b.stripe_payment_intent_id IS NULL THEN 0
		            ELSE b.price - COALESCE((SELECT sum(refund_amount)
		                                     FROM refund_audit_log
		                                     WHERE booking_id = b.id), 0)
		       END,
		       c.name, i.name, coalesce(b.service_address, ''), b.instructor_id,
		       coalesce(b.transmission, '')
		FROM bookings b
		JOIN clients c ON c.id = b.client_id
		JOIN instructors i ON i.id = b.instructor_id
		WHERE b.tenant_id = ?`
	args := []any{st.TenantID}

	if !st.IsOwner() {
		sql += " AND b.instructor_id = ?"
		args = append(args, st.InstructorID)
	}
	if fromDate != "" {
		sql += " AND b.start_time >= ? AND b.start_time <= ?"
		args = append(args, fromDate, toDate+"T23:59")
	}
	if q != "" {
		// `%` and `_` are LIKE wildcards, so searching for "50%" would match
		// every row without escaping. SQLite folds case only for ASCII,
		// hence lower() on both sides.
		term := "%" + escapeLike(strings.ToLower(q)) + "%"
		sql += ` AND (lower(c.name) LIKE ? ESCAPE '\'
		          OR lower(c.email) LIKE ? ESCAPE '\'
		          OR lower(i.name) LIKE ? ESCAPE '\'
		          OR lower(b.start_time) LIKE ? ESCAPE '\'
		          OR lower(b.status) LIKE ? ESCAPE '\')`
		args = append(args, term, term, term, term, term)
	}
	sql += " ORDER BY b.start_time DESC LIMIT 200"

	rows, err := s.db.Query(sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []bookingRow
	for rows.Next() {
		var b bookingRow
		var instructorID, transmission string
		if err := rows.Scan(&b.ID, &b.StartTime, &b.EndTime, &b.Price, &b.Status,
			&b.Refundable, &b.ClientName, &b.InstructorName, &b.ServiceAddress,
			&instructorID, &transmission); err != nil {
			return nil, err
		}
		// Rendered here rather than in the template: the stored value is
		// an identifier, the label is what the school calls it, and a
		// booking whose option has since been dropped still has to read
		// as something true.
		b.Transmission = s.cfg.TransmissionLabel(transmission)
		b.Mine = st.IsOwner() || instructorID == st.InstructorID
		out = append(out, b)
	}
	return out, rows.Err()
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// dashStat is one headline figure.
type dashStat struct {
	Label string
	Value string
	Note  string
}

// dashboardStats answers the questions somebody opening this page at 7am
// actually has: what am I doing today, what is coming, and is anything
// unpaid. Scoped like everything else — an instructor sees their own
// numbers, the owner sees the school's.
func (s *Server) dashboardStats(st Staff, today string) []dashStat {
	mine := ""
	args := []any{st.TenantID}
	if !st.IsOwner() {
		mine = " AND b.instructor_id = ?"
		args = append(args, st.InstructorID)
	}

	count := func(where string, extra ...any) int {
		var n int
		s.db.QueryRow(`SELECT count(*) FROM bookings b
		               WHERE b.tenant_id = ?`+mine+" "+where,
			append(append([]any{}, args...), extra...)...).Scan(&n)
		return n
	}
	sum := func(where string, extra ...any) float64 {
		var v float64
		s.db.QueryRow(`SELECT COALESCE(sum(b.price), 0) FROM bookings b
		               WHERE b.tenant_id = ?`+mine+" "+where,
			append(append([]any{}, args...), extra...)...).Scan(&v)
		return v
	}

	weekEnd := domain.AddDays(today, 7)
	return []dashStat{
		{
			Label: "Today",
			Value: itoa(count(`AND b.status = 'confirmed' AND substr(b.start_time,1,10) = ?`, today)),
			Note:  "lessons booked",
		},
		{
			Label: "Next 7 days",
			Value: itoa(count(`AND b.status = 'confirmed'
			                   AND substr(b.start_time,1,10) > ? AND substr(b.start_time,1,10) <= ?`,
				today, weekEnd)),
			Note: "coming up",
		},
		{
			Label: "Next 7 days",
			Value: money(sum(`AND b.status = 'confirmed'
			                  AND substr(b.start_time,1,10) >= ? AND substr(b.start_time,1,10) <= ?`,
				today, weekEnd)),
			Note: "booked in",
		},
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
