package web

import (
	"log/slog"
	"net/http"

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

	// A browser redirect, not hx.SeeOther: this arrives as a top-level
	// navigation from Google, never as an htmx request.
	http.Redirect(w, r, returnTo, http.StatusFound)
}
