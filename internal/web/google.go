package web

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/domain"
)

// handleGoogleStart sends the person to Google.
func (s *Server) handleGoogleStart(w http.ResponseWriter, r *http.Request) {
	if s.google == nil {
		fail(w, r, http.StatusNotFound, "Google sign-in isn't set up.")
		return
	}
	url, err := s.google.AuthURL(safeReturnTo(r.URL.Query().Get("returnTo")))
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't start Google sign-in.")
		return
	}
	http.Redirect(w, r, url, http.StatusFound)
}

// handleGoogleCallback finishes the flow.
//
// Google sends the browser here with a code and the state we signed. Both
// are checked before anything is written: the state is the CSRF defence,
// and a callback whose state we did not sign is somebody else's login being
// replayed at us.
func (s *Server) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	if s.google == nil {
		fail(w, r, http.StatusNotFound, "Google sign-in isn't set up.")
		return
	}

	q := r.URL.Query()

	// The person pressed cancel on Google's screen. Not an error worth a
	// page of its own.
	if q.Get("error") != "" {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}

	returnTo, ok := s.google.VerifyState(q.Get("state"))
	if !ok {
		slog.Warn("google callback with an invalid state", "path", r.URL.Path)
		fail(w, r, http.StatusBadRequest,
			"That sign-in link has expired. Please try again.")
		return
	}

	profile, err := s.google.Exchange(r.Context(), q.Get("code"))
	if err != nil {
		slog.Error("google exchange failed", "err", err)
		fail(w, r, http.StatusBadGateway,
			"Google couldn't complete the sign-in. Please try again.")
		return
	}

	// Google is for learners. Staff sign in with a password.
	//
	// Checked before anything is linked, so refusing leaves no account row
	// pointing at a staff user. The reason is not cosmetic: an instructor's
	// access is the keys to every learner's contact details and the whole
	// school's money, and that boundary should not rest on whoever controls
	// a Google account that happens to carry the same address. A school
	// that later wants it can lift this; what it must not do is arrive by
	// accident because the button is on a shared login page.
	staff, err := s.isStaffEmail(profile.Email)
	if err != nil {
		slog.Error("google: could not check whether the address is staff", "err", err)
		fail(w, r, http.StatusInternalServerError, "Couldn't sign you in just now.")
		return
	}
	if staff {
		http.Redirect(w, r, "/login?staff=1", http.StatusFound)
		return
	}

	userID, err := auth.LinkOrCreateUser(s.db, profile, domain.NewID)
	if err == auth.ErrEmailNotVerified {
		fail(w, r, http.StatusForbidden,
			"Google hasn't verified that email address, so we can't use it to sign in.")
		return
	}
	if err != nil {
		slog.Error("google link failed", "err", err)
		fail(w, r, http.StatusInternalServerError, "Couldn't sign you in just now.")
		return
	}

	if err := s.sessions.Create(w, userID); err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't start your session.")
		return
	}

	// afterLogin, the same as the password form, rather than returnTo
	// raw. returnTo is empty whenever nobody asked for a particular page,
	// and http.Redirect resolves an empty relative URL against the
	// request's own directory — so signing in landed people on
	// /api/auth/callback/, which is a 404 with no clue in it.
	//
	// A browser redirect, not hx.SeeOther: this arrives as a top-level
	// navigation from Google, never as an htmx request.
	http.Redirect(w, r, s.afterLogin(userID, returnTo), http.StatusFound)
}

// isStaffEmail reports whether an active instructor holds this address.
//
// Deactivated staff are excluded deliberately: somebody who was removed is
// no longer staff, and if they come back as a learner there is nothing to
// protect. requireInstructor still bounces them from the staff side.
func (s *Server) isStaffEmail(email string) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return false, nil
	}
	var n int
	err := s.db.QueryRow(`
		SELECT count(*) FROM instructors i
		JOIN user u ON u.id = i.user_id
		WHERE lower(u.email) = ? AND i.deactivated_at IS NULL`, email).Scan(&n)
	return n > 0, err
}
