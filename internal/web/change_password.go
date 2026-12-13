package web

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

// passwordCard is what every signed-in person sees about their password,
// whatever their role.
//
// One card, rendered on Settings for staff and My account for learners.
// The flow is identical for both — there is nothing role-specific about
// changing your own password — so duplicating it would only be two places
// to fix the next time something about it is wrong.
type passwordCard struct {
	// HasPassword is false for a Google-only account, which has no
	// credential row and so no current password to confirm.
	HasPassword bool
	Email       string
	Message     string
	Error       string
}

func (s *Server) passwordCardFor(userID, email string) passwordCard {
	return passwordCard{HasPassword: s.sessions.HasPassword(userID), Email: email}
}

// handleChangePassword changes the signed-in person's own password.
//
// Deliberately not gated on a role: an owner, an instructor and a learner
// all reach it, and all it can ever touch is the account behind the
// session making the request. There is no user id in the form, so there
// is nothing to tamper with.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	user, err := s.sessions.FromRequest(r)
	if err != nil {
		hx.SeeOther(w, r, "/login?returnTo="+r.URL.Path)
		return
	}

	current := r.FormValue("current")
	next := r.FormValue("new")
	confirm := r.FormValue("confirm")

	done := func(message, errMsg string, status int) {
		card := s.passwordCardFor(user.ID, user.Email)
		card.Message, card.Error = message, errMsg
		renderNamed(w, r, "password-card", card, status)
	}

	if !s.sessions.HasPassword(user.ID) {
		// Nothing to change. Saying so beats a wrong-password error for
		// a password that was never set.
		done("", "This account signs in with Google. Use “Forgotten your password?” "+
			"on the login page to set one.", http.StatusBadRequest)
		return
	}
	if len(next) < minPasswordLength {
		done("", "Please choose a password of at least 8 characters.", http.StatusUnprocessableEntity)
		return
	}
	if next != confirm {
		done("", "Those two passwords don't match.", http.StatusUnprocessableEntity)
		return
	}
	if strings.TrimSpace(current) == "" {
		done("", "Please enter your current password.", http.StatusUnprocessableEntity)
		return
	}

	// Throttled on the address, like signing in: this form takes a
	// password and says whether it was right, which is a guessing oracle
	// if it answers all day.
	if !s.loginLimiter.allow(user.Email, s.now()) {
		done("", "Too many attempts. Please wait a few minutes.", http.StatusTooManyRequests)
		return
	}

	err = s.sessions.ChangePassword(user.ID, current, next, s.now())
	if errors.Is(err, auth.ErrWrongPassword) {
		done("", "That isn't your current password.", http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		slog.Error("could not change a password", "err", err)
		done("", "Couldn't change your password just now.", http.StatusInternalServerError)
		return
	}
	s.loginLimiter.reset(user.Email)

	// Every other session ends. If the reason for changing it is that
	// somebody else knows the old one, this is the part that locks them
	// out; staying signed in here is what stops it being a nuisance.
	if err := s.sessions.DestroyAllFor(user.ID); err != nil {
		slog.Error("could not revoke sessions after a password change", "err", err)
	}
	if err := s.sessions.Create(w, user.ID); err != nil {
		slog.Error("could not re-establish a session after a password change", "err", err)
		hx.SeeOther(w, r, "/login")
		return
	}

	if tenantID, _, _, err := s.tenant(); err == nil {
		booking.Log(s.db, tenantID, booking.ActorStaff, user.Name,
			"account.password", "Password changed", "user", user.ID, s.now())
	}

	done("Password changed. Any other device signed in as you has been signed out.",
		"", http.StatusOK)
}
