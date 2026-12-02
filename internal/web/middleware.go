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
			// Either a customer, or someone who has been removed. The login
			// page explains the second case rather than looping silently.
			hx.SeeOther(w, r, "/login?removed=1")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "Couldn't check your access.")
			return
		}

		next(w, r.WithContext(context.WithValue(r.Context(), staffKey, st)))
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
