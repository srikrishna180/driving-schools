package web

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
)

// The phone app's API.
//
// Separate from api.go, which the React front end was written against and
// which authenticates with the browser's session cookie. A native app has
// no cookie jar worth relying on, so these endpoints carry an
// `Authorization: Bearer` token minted by auth.CreateToken — into the same
// `session` table the browser uses, so revoking sessions after a password
// change reaches the phone too.
//
// The rules are the HTML handlers' rules, unchanged:
//
//   - Identity comes from the token, never the body.
//   - Permission is checked on every write by the same s.guard the web form
//     uses, so a listing and the action behind it cannot disagree.
//   - Someone else's record answers "not found", never "forbidden", so the
//     response cannot be used to discover which ids exist.
//   - Times go out as the naive wall-clock strings they are stored as, AND
//     pre-formatted for display. The app must not parse them as instants:
//     there is no zone in the string, so a phone in another timezone would
//     render every lesson at the wrong hour.

/* --------------------------------------------------------------- shapes */

type appUser struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	// Role is "owner" or "instructor". There is no third value: a learner
	// never gets a token.
	Role    string `json:"role"`
	IsOwner bool   `json:"isOwner"`
}

type appSessionResponse struct {
	Token     string  `json:"token"`
	ExpiresAt string  `json:"expiresAt"`
	User      appUser `json:"user"`
}

// appBooking is one lesson as the app shows it.
//
// Both the raw time and the labels: the raw string is what an action posts
// back and what sorting uses, the labels are what the screen renders. The
// labels are built here rather than on the phone because the formatting
// rules belong to the school's timezone, which the server knows and the
// device does not.
type appBooking struct {
	ID             string  `json:"id"`
	StartTime      string  `json:"startTime"`
	EndTime        string  `json:"endTime"`
	DateLabel      string  `json:"dateLabel"`
	TimeLabel      string  `json:"timeLabel"`
	Price          float64 `json:"price"`
	Status         string  `json:"status"`
	ClientName     string  `json:"clientName"`
	InstructorName string  `json:"instructorName"`
	ServiceAddress string  `json:"serviceAddress"`
	Transmission   string  `json:"transmission"`
	// Mine says whether this viewer may act on the booking. The app hides
	// the buttons when it is false; the server refuses them regardless.
	Mine bool `json:"mine"`
	// Past is decided here, in the school's timezone. A phone that worked
	// it out from the naive string would get it wrong by hours.
	Past bool `json:"past"`
}

type appBookingDetail struct {
	appBooking
	ClientEmail string `json:"clientEmail"`
	ClientPhone string `json:"clientPhone"`
}

type appStat struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Note  string `json:"note"`
}

type appTodayResponse struct {
	Date      string       `json:"date"`
	DateLabel string       `json:"dateLabel"`
	Stats     []appStat    `json:"stats"`
	Bookings  []appBooking `json:"bookings"`
}

type appClient struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	Phone    string  `json:"phone"`
	Address  string  `json:"address"`
	Guest    bool    `json:"guest"`
	Bookings int     `json:"bookings"`
	Credit   float64 `json:"credit"`
}

type appClientDetail struct {
	appClient
	Taken    int          `json:"taken"`
	Upcoming []appBooking `json:"upcoming"`
	Past     []appBooking `json:"past"`
}

/* ----------------------------------------------------------- middleware */

// requireStaffAPI is requireStaff for the app: same two questions, a
// different answer shape.
//
// A redirect is useless to a native client — it would follow it and parse
// the login page as JSON — so both failures are statuses the app can act
// on. The second question still matters: a deactivated instructor's
// password keeps authenticating, so employment has to be checked here and
// not left to the credential.
func (s *Server) requireStaffAPI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := s.sessions.FromBearer(r)
		if err != nil {
			apiFail(w, http.StatusUnauthorized, "Please sign in again.")
			return
		}

		var st Staff
		st.User = user
		err = s.db.QueryRow(`
			SELECT id, tenant_id, role FROM instructors
			WHERE user_id = ? AND deactivated_at IS NULL`, user.ID,
		).Scan(&st.InstructorID, &st.TenantID, &st.Role)

		if errors.Is(err, sql.ErrNoRows) {
			// A valid session belonging to somebody who is not staff — a
			// learner, or an instructor who has been removed. 401 rather
			// than 403 because the app has no other mode: the only way
			// forward is to sign in as somebody else, which is what the
			// client does when it sees a 401.
			apiFail(w, http.StatusUnauthorized, "This app is for the school's staff.")
			return
		}
		if err != nil {
			apiFail(w, http.StatusInternalServerError, "Couldn't check your access.")
			return
		}

		// Every use pushes the expiry out, so an app opened regularly never
		// signs its owner out while they are standing beside a car.
		s.sessions.TouchToken(auth.BearerToken(r))

		next(w, r.WithContext(withStaff(r, st)))
	}
}

// requireOwnerAPI gates what only the owner may see, and answers 404 for
// everybody else — an instructor has no business knowing the endpoint is
// there. The learner list it protects carries contact details and spending
// for people they never teach.
func (s *Server) requireOwnerAPI(next http.HandlerFunc) http.HandlerFunc {
	return s.requireStaffAPI(func(w http.ResponseWriter, r *http.Request) {
		if !staffFrom(r).IsOwner() {
			apiFail(w, http.StatusNotFound, "Not found.")
			return
		}
		next(w, r)
	})
}

/* -------------------------------------------------------------- signing in */

// handleAppSignIn mints a token for a staff member.
//
// Every property of the HTML form holds: one message whether the address is
// unknown or the password wrong, a hash computed even for an unknown
// address so the timing does not say which, and the same per-address
// limiter — the app would otherwise be a way around the throttle the web
// form has.
func (s *Server) handleAppSignIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in)

	address := strings.ToLower(strings.TrimSpace(in.Email))
	if address == "" || in.Password == "" {
		apiFail(w, http.StatusBadRequest, "Enter your email address and password.")
		return
	}

	if !s.loginLimiter.allow(address, s.now()) {
		apiFail(w, http.StatusTooManyRequests,
			"Too many attempts. Please wait a minute and try again.")
		return
	}

	const wrong = "That email or password isn't right."

	var userID, stored string
	err := s.db.QueryRow(`
		SELECT u.id, a.password
		FROM user u JOIN account a ON a.user_id = u.id
		WHERE lower(u.email) = ? AND a.provider_id = 'credential'
		  AND a.password IS NOT NULL`, address,
	).Scan(&userID, &stored)

	if errors.Is(err, sql.ErrNoRows) {
		// Hashed anyway, against a throwaway. Returning early for an
		// unknown address is measurably faster, and that difference is an
		// account-existence oracle on its own.
		auth.VerifyPassword("0000000000000000000000000000000f:"+strings.Repeat("0", 128), in.Password)
		apiFail(w, http.StatusUnauthorized, wrong)
		return
	}
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't sign you in just now.")
		return
	}
	if !auth.VerifyPassword(stored, in.Password) {
		apiFail(w, http.StatusUnauthorized, wrong)
		return
	}

	var instructorID, role, name, onFile string
	err = s.db.QueryRow(`
		SELECT i.id, i.role, u.name, u.email FROM instructors i
		JOIN user u ON u.id = i.user_id
		WHERE i.user_id = ? AND i.deactivated_at IS NULL`, userID,
	).Scan(&instructorID, &role, &name, &onFile)

	if errors.Is(err, sql.ErrNoRows) {
		// They authenticated perfectly well; there is simply nothing in
		// this app for them. Refused here rather than letting them in to
		// a shell that 401s on every screen, and it leaks nothing they
		// did not already know about their own account.
		apiFail(w, http.StatusForbidden, "This app is for the school's staff.")
		return
	}
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't sign you in just now.")
		return
	}

	token, expires, err := s.sessions.CreateToken(userID)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't start your session.")
		return
	}
	s.loginLimiter.reset(address)

	writeJSON(w, http.StatusOK, appSessionResponse{
		Token:     token,
		ExpiresAt: expires.UTC().Format(time.RFC3339),
		User: appUser{
			ID: userID, Name: name, Email: onFile,
			Role: role, IsOwner: role == "owner",
		},
	})
}

// handleAppSignOut deletes the token, rather than waiting for it to expire:
// a phone that has been lost should stop working the moment its owner says
// so. Ungated and idempotent — an app discarding a token it can no longer
// use should not have to succeed at authenticating first.
func (s *Server) handleAppSignOut(w http.ResponseWriter, r *http.Request) {
	if token := auth.BearerToken(r); token != "" {
		s.sessions.RevokeToken(token)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"signedOut": true})
}

// handleAppAccountDelete is "Delete my account" in the app.
//
// The owner is refused: their account is the school's, and deleting it
// would leave a school nobody can run. They transfer ownership on the web
// first, or ask us to close the school.
//
// For anybody else it does what an owner removing them does (off the
// team, future availability cleared), then removes what is theirs rather
// than the school's: their password, every session, their calendar feed,
// and their email address. Their name stays on lessons they already
// taught, because "who taught this lesson" is the school's record.
//
// Somebody who is also a learner at the school keeps their sign-in for
// that side: only the staff part of them is removed.
func (s *Server) handleAppAccountDelete(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	if st.IsOwner() {
		apiFail(w, http.StatusConflict,
			"You own this school, so your account can't be deleted from the app. Transfer ownership in the web dashboard first, or contact support to close the school.")
		return
	}

	var learner int
	s.db.QueryRow(`SELECT COUNT(*) FROM clients WHERE user_id = ?`, st.ID).Scan(&learner)

	today := domain.TodayIn(s.timezone(), s.now())
	gone := "deleted-" + st.InstructorID + "@deleted.invalid"
	err := s.db.Tx(func(tx *sql.Tx) error {
		if err := deactivateInstructor(tx, st.InstructorID, today); err != nil {
			return err
		}
		for _, stmt := range []struct {
			sql  string
			args []any
		}{
			{`UPDATE instructors SET email = ? WHERE id = ?`, []any{gone, st.InstructorID}},
			{`DELETE FROM calendar_feeds WHERE instructor_id = ?`, []any{st.InstructorID}},
			{`DELETE FROM external_busy WHERE instructor_id = ?`, []any{st.InstructorID}},
			{`DELETE FROM session WHERE user_id = ?`, []any{st.ID}},
		} {
			if _, err := tx.Exec(stmt.sql, stmt.args...); err != nil {
				return err
			}
		}
		if learner > 0 {
			return nil
		}
		for _, stmt := range []struct {
			sql  string
			args []any
		}{
			{`DELETE FROM account WHERE user_id = ?`, []any{st.ID}},
			{`UPDATE user SET email = ?, image = NULL WHERE id = ?`, []any{gone, st.ID}},
		} {
			if _, err := tx.Exec(stmt.sql, stmt.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't delete your account. Try again in a moment.")
		return
	}

	booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
		"staff.account_deleted", "Deleted their own account from the app",
		"instructor", st.InstructorID, s.now())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAppMe(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	writeJSON(w, http.StatusOK, appUser{
		ID: st.ID, Name: st.Name, Email: st.Email,
		Role: st.Role, IsOwner: st.IsOwner(),
	})
}

/* ------------------------------------------------------------- the diary */

// handleAppToday is the first screen: what am I doing today, and the three
// figures somebody opening this at 7am actually wants.
func (s *Server) handleAppToday(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, _, tz, _ := s.tenant()
	today := domain.TodayIn(tz, s.now())

	rows, err := s.listBookings(st, "", today, today)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load today's schedule.")
		return
	}

	writeJSON(w, http.StatusOK, appTodayResponse{
		Date:      today,
		DateLabel: domain.FormatDateLong(today),
		Stats:     appStats(s.dashboardStats(st, today)),
		// Today reads forwards. listBookings sorts newest first, which is
		// right for a search result and wrong for a day's work.
		Bookings: appBookings(reverse(rows), tz, s.now()),
	})
}

// handleAppBookings lists upcoming or past lessons.
//
// The split is made here, in the school's timezone, for the same reason the
// labels are: the phone cannot do it from a string with no zone in it.
func (s *Server) handleAppBookings(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, _, tz, _ := s.tenant()
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	scope := r.URL.Query().Get("scope")
	if scope == "" {
		scope = "upcoming"
	}
	if scope != "upcoming" && scope != "past" {
		apiFail(w, http.StatusBadRequest, "Unknown scope.", "scope")
		return
	}

	rows, err := s.listBookings(st, q, "", "")
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load the bookings.")
		return
	}

	now := s.now()
	out := []appBooking{}
	for _, b := range appBookings(rows, tz, now) {
		if b.Past == (scope == "past") {
			out = append(out, b)
		}
	}
	// Upcoming reads forwards — the next lesson belongs at the top. Past
	// reads backwards, which is the order listBookings already gives.
	if scope == "upcoming" {
		out = reverseApp(out)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"scope": scope, "query": q, "bookings": out,
	})
}

// handleAppBooking is one lesson, with the learner's phone number on it —
// the thing an instructor standing in the wrong street actually needs.
//
// Permission goes through s.guard, the same check the action uses, so a
// booking the app would refuse to act on is also one it cannot read.
func (s *Server) handleAppBooking(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, _, tz, _ := s.tenant()
	id := r.PathValue("id")

	var out appBookingDetail
	err := s.guard(st, id, func() error {
		row, email, phone, err := s.bookingForApp(st, id)
		if err != nil {
			return err
		}
		out = appBookingDetail{
			appBooking:  oneAppBooking(row, tz, s.now()),
			ClientEmail: email,
			ClientPhone: phone,
		}
		return nil
	})
	if err != nil {
		apiFail(w, http.StatusNotFound, "That booking doesn't exist.")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// bookingForApp reads one row. Tenant-scoped as well as guarded, so a
// mistake in either place still refuses.
func (s *Server) bookingForApp(st Staff, id string) (bookingRow, string, string, error) {
	var b bookingRow
	var instructorID, transmission, email, phone string
	err := s.db.QueryRow(`
		SELECT b.id, b.start_time, b.end_time, b.price, b.status,
		       c.name, i.name, coalesce(b.service_address, ''),
		       b.instructor_id, coalesce(b.transmission, ''),
		       coalesce(c.email, ''), coalesce(c.phone, '')
		FROM bookings b
		JOIN clients c ON c.id = b.client_id
		JOIN instructors i ON i.id = b.instructor_id
		WHERE b.id = ? AND b.tenant_id = ?`, id, st.TenantID,
	).Scan(&b.ID, &b.StartTime, &b.EndTime, &b.Price, &b.Status,
		&b.ClientName, &b.InstructorName, &b.ServiceAddress,
		&instructorID, &transmission, &email, &phone)
	if err != nil {
		return b, "", "", err
	}
	b.Transmission = s.cfg.TransmissionLabel(transmission)
	b.Mine = st.IsOwner() || instructorID == st.InstructorID
	return b, email, phone, nil
}

// handleAppAction is the web form's action, over JSON.
//
// It calls the same applyBookingAction, which is why it exists at all: the
// permission check and the audit line are inside that function, so neither
// transport can forget one. The status mapping mirrors the HTML handler —
// "no such action" is the caller's mistake, a refusal is a conflict the
// person should read.
func (s *Server) handleAppAction(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	var in struct {
		Intent string `json:"intent"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in)

	err := s.applyBookingAction(r.Context(), st, r.PathValue("id"), in.Intent)
	if errors.Is(err, errUnknownAction) {
		apiFail(w, http.StatusBadRequest, "Unknown action.", "intent")
		return
	}
	if err != nil {
		apiFail(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

/* ------------------------------------------------------------- learners */

func (s *Server) handleAppClients(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	rows, err := s.listClients(st.TenantID, q)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load the learners.")
		return
	}

	out := make([]appClient, 0, len(rows))
	for _, c := range rows {
		out = append(out, appClientOf(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{"query": q, "clients": out})
}

// handleAppClient is one learner and their history, which is the point of
// the screen: on a return visit whoever is teaching them sees what happened
// last time.
//
// The notes are deliberately not here. booking_notes is staff-only and this
// is staff, but a note is written for whoever sees the person next and
// belongs on a screen made for writing it; shipping it to a list view would
// put clinical shorthand on a phone screen in a learner's car.
func (s *Server) handleAppClient(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, _, tz, _ := s.tenant()
	id := r.PathValue("id")

	rows, err := s.listClients(st.TenantID, "")
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load that learner.")
		return
	}

	var found *clientRow
	for i := range rows {
		if rows[i].ID == id {
			found = &rows[i]
			break
		}
	}
	if found == nil {
		// Another school's learner, or none at all. Not found either way:
		// the response must not say which.
		apiFail(w, http.StatusNotFound, "That learner doesn't exist.")
		return
	}

	lessons, err := s.lessonsFor(st, id, tz)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load that learner.")
		return
	}

	out := appClientDetail{
		appClient: appClientOf(*found),
		Upcoming:  []appBooking{},
		Past:      []appBooking{},
	}
	now := s.now()
	for _, l := range lessons {
		b := appBooking{
			ID: l.ID, StartTime: l.StartTime, EndTime: l.EndTime,
			DateLabel: domain.FormatDateLong(dateOf(l.StartTime)),
			TimeLabel: timeRange(l.StartTime, l.EndTime),
			Price:     l.Price, Status: l.Status,
			ClientName: found.Name, InstructorName: l.Instructor,
			ServiceAddress: l.Address, Mine: l.Mine,
			Past: domain.IsPast(l.StartTime, tz, now),
		}
		// Lessons that actually happened. Not len(Past): that counts the
		// ones they cancelled and the ones they did not turn up to, and
		// "5 lessons taken" when two never ran is a figure somebody
		// quotes back at you. Counted by status rather than by which
		// list it lands in, so a lesson marked done early still counts.
		if l.Status == "completed" {
			out.Taken++
		}
		if b.Past {
			out.Past = append(out.Past, b)
		} else {
			out.Upcoming = append(out.Upcoming, b)
		}
	}
	out.Upcoming = reverseApp(out.Upcoming)

	writeJSON(w, http.StatusOK, out)
}

/* --------------------------------------------------------------- mapping */

func appClientOf(c clientRow) appClient {
	return appClient{
		ID: c.ID, Name: c.Name, Email: c.Email, Phone: c.Phone,
		Address: c.Address, Guest: c.Guest,
		Bookings: c.Bookings, Credit: c.Credit,
	}
}

func appStats(in []dashStat) []appStat {
	out := make([]appStat, 0, len(in))
	for _, s := range in {
		out = append(out, appStat{Label: s.Label, Value: s.Value, Note: s.Note})
	}
	return out
}

func appBookings(rows []bookingRow, tz string, now time.Time) []appBooking {
	out := make([]appBooking, 0, len(rows))
	for _, b := range rows {
		out = append(out, oneAppBooking(b, tz, now))
	}
	return out
}

func oneAppBooking(b bookingRow, tz string, now time.Time) appBooking {
	return appBooking{
		ID: b.ID, StartTime: b.StartTime, EndTime: b.EndTime,
		DateLabel:  domain.FormatDateLong(dateOf(b.StartTime)),
		TimeLabel:  timeRange(b.StartTime, b.EndTime),
		Price:      b.Price,
		Status:     b.Status,
		ClientName: b.ClientName, InstructorName: b.InstructorName,
		ServiceAddress: b.ServiceAddress, Transmission: b.Transmission,
		Mine: b.Mine,
		Past: domain.IsPast(b.StartTime, tz, now),
	}
}

// dateOf takes the date half of a stored "2026-08-27T09:00".
//
// Not time.Parse: there is no zone in the string, so parsing it makes the
// server guess one, and every timezone bug in this app has started that
// way.
func dateOf(naive string) string {
	date, _, _ := strings.Cut(naive, "T")
	return date
}

func clockOf(naive string) string {
	_, clock, _ := strings.Cut(naive, "T")
	return clock
}

// timeRange reads "9:00 AM – 10:00 AM", which is what a person scanning a
// day's work needs: not when it starts, but how long it takes.
func timeRange(start, end string) string {
	return domain.FormatTime(clockOf(start)) + " – " + domain.FormatTime(clockOf(end))
}

func reverse(in []bookingRow) []bookingRow {
	out := make([]bookingRow, 0, len(in))
	for i := len(in) - 1; i >= 0; i-- {
		out = append(out, in[i])
	}
	return out
}

func reverseApp(in []appBooking) []appBooking {
	out := make([]appBooking, 0, len(in))
	for i := len(in) - 1; i >= 0; i-- {
		out = append(out, in[i])
	}
	return out
}

/* --------------------------------------------------------------- routing */

// appAPIRoutes mounts the phone app's endpoints.
//
// Every one behind requireStaffAPI or requireOwnerAPI, named here rather
// than inside each handler, so a route added to this list cannot be
// forgotten on the way in.
func (s *Server) appAPIRoutes(mux *http.ServeMux) {
	staff := func(method, path string, h http.HandlerFunc) {
		mux.HandleFunc(method+" /api/v1"+path, s.requireStaffAPI(h))
	}
	owner := func(method, path string, h http.HandlerFunc) {
		mux.HandleFunc(method+" /api/v1"+path, s.requireOwnerAPI(h))
	}

	mux.HandleFunc("POST /api/v1/session", s.handleAppSignIn)
	mux.HandleFunc("DELETE /api/v1/session", s.handleAppSignOut)

	staff("GET", "/me", s.handleAppMe)
	staff("DELETE", "/account", s.handleAppAccountDelete)
	staff("GET", "/today", s.handleAppToday)
	staff("GET", "/bookings", s.handleAppBookings)
	staff("GET", "/bookings/{id}", s.handleAppBooking)
	staff("POST", "/bookings/{id}/action", s.handleAppAction)

	// Owner-only, like the web list: it carries contact details and
	// spending for people an individual instructor never teaches.
	owner("GET", "/clients", s.handleAppClients)
	owner("GET", "/clients/{id}", s.handleAppClient)
}
