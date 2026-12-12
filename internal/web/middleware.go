package web

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

// Staff is a signed-in member of staff, resolved from the session.
type Staff struct {
	auth.User
	InstructorID string
	TenantID     string
	Role         string
}

// IsOwner reports whether this person manages the whole school.
func (s Staff) IsOwner() bool { return s.Role == "owner" }

type ctxKey int

const staffKey ctxKey = iota

// staffFrom reads the staff member a requireStaff handler put in context.
func staffFrom(r *http.Request) Staff {
	v, _ := r.Context().Value(staffKey).(Staff)
	return v
}

// withStaff is the other half of staffFrom. One key, shared by the web and
// the app guards, so a handler written for one transport reads the same
// value under the other — which is what lets buildClientDetail and friends
// serve both.
func withStaff(r *http.Request, st Staff) context.Context {
	return context.WithValue(r.Context(), staffKey, st)
}

// requireStaff gates the staff screens.
//
// Two separate questions, and both matter: is this a valid session, and does
// it belong to someone who still works here. A deactivated instructor's
// password keeps authenticating — better-auth knows nothing about employment
// — so the boundary has to be the app.
func (s *Server) requireStaff(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := s.sessions.FromRequest(r)
		if err != nil {
			hx.SeeOther(w, r, "/login?returnTo="+r.URL.Path)
			return
		}

		var st Staff
		st.User = user
		err = s.db.QueryRow(`
			SELECT id, tenant_id, role FROM instructors
			WHERE user_id = ? AND deactivated_at IS NULL`, user.ID,
		).Scan(&st.InstructorID, &st.TenantID, &st.Role)

		if errors.Is(err, sql.ErrNoRows) {
			// No ACTIVE instructor row, which is two different people:
			// somebody who was removed from the team, and a customer who
			// was never on it. Telling a learner who mistyped /dashboard
			// that they have been "removed" is alarming and untrue, so
			// the two are separated here.
			hx.SeeOther(w, r, s.whereInsteadOfStaff(user.ID, r.URL.Path))
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "Couldn't check your access.")
			return
		}

		next(w, r.WithContext(withStaff(r, st)))
	}
}

// requireOwner gates what only the owner may see.
//
// Hiding a field in the template is not enough — the data still travels in
// the response. Pages that name every colleague's rate and the whole
// cancellation policy are refused outright.
func (s *Server) requireOwner(next http.HandlerFunc) http.HandlerFunc {
	return s.requireStaff(func(w http.ResponseWriter, r *http.Request) {
		if !staffFrom(r).IsOwner() {
			// 404 rather than 403: an instructor has no business knowing
			// the page exists.
			fail(w, r, http.StatusNotFound, "Page not found.")
			return
		}
		next(w, r)
	})
}

// whereInsteadOfStaff decides where to send somebody who reached a staff
// page without being staff.
//
// A removed instructor goes to the login page, which explains what
// happened — their password still works, so without the explanation they
// would sign in and bounce straight back here. A customer goes to their own
// area, because they are signed in perfectly well, just not as staff.
func (s *Server) whereInsteadOfStaff(userID, path string) string {
	var deactivated int
	s.db.QueryRow(`SELECT count(*) FROM instructors
	               WHERE user_id = ? AND deactivated_at IS NOT NULL`, userID).Scan(&deactivated)
	if deactivated > 0 {
		return removedDestination
	}

	var isCustomer int
	s.db.QueryRow(`SELECT count(*) FROM clients WHERE user_id = ?`, userID).Scan(&isCustomer)
	if isCustomer > 0 {
		return "/my-bookings"
	}

	// Signed in, but neither staff nor a customer of this school — an
	// account that has never booked. The booking page is the only thing
	// here for them.
	return "/book"
}

// removedDestination is where a removed instructor is sent, and the one
// value handleLoginForm must not bounce back from.
const removedDestination = "/login?removed=1"
