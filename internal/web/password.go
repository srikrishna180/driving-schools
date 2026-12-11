package web

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

// minPasswordLength is deliberately a length and nothing else.
//
// Composition rules ("one capital, one symbol") push people towards
// Password1! and away from a long passphrase. Length is the part that
// actually costs an attacker anything.
const minPasswordLength = 8

type passwordView struct {
	Title      string
	SchoolName string
	Token      string
	Message    string
	Error      string
	Done       bool
	// Dead is a link that has expired or already been used. Decided
	// before the form is drawn, so nobody chooses a password only to be
	// told afterwards that it was never going to work.
	Dead bool
}

func (s *Server) handleForgotForm(w http.ResponseWriter, r *http.Request) {
	_, schoolName, _, _ := s.tenant()
	render(w, r, "forgot", passwordView{Title: "Reset your password", SchoolName: schoolName})
}

// handleForgot sends a reset link, and says the same thing either way.
func (s *Server) handleForgot(w http.ResponseWriter, r *http.Request) {
	address := strings.TrimSpace(r.FormValue("email"))
	_, schoolName, _, _ := s.tenant()

	view := passwordView{SchoolName: schoolName, Done: true}
	// Identical whether or not the address exists. Anything else turns
	// this form into a way to discover who has an account.
	view.Message = "If that address has an account, a reset link is on its way."

	// Harder rate limit than sign-in: this endpoint sends mail to an
	// address the caller chose, so without one the app is a way to flood
	// somebody's inbox.
	if !s.resetLimiter.allow(strings.ToLower(address), s.now()) {
		renderNamed(w, r, "forgot-form", view, http.StatusOK)
		return
	}

	token, _, err := s.sessions.CreateResetToken(address, s.now())
	if err != nil {
		slog.Error("could not create a reset token", "err", err)
	}

	if token != "" {
		go s.mail.Send(detach(r), email.Message{
			To:      address,
			Subject: "Reset your password",
			Body: "Someone asked to reset the password for this account.\n\n" +
				s.appURL + "/reset-password?token=" + token + "\n\n" +
				"The link works once and expires in an hour. If this wasn't you, " +
				"nothing has changed and you can ignore this.\n",
		})
	}

	renderNamed(w, r, "forgot-form", view, http.StatusOK)
}

func (s *Server) handleResetForm(w http.ResponseWriter, r *http.Request) {
	_, schoolName, _, _ := s.tenant()
	token := r.URL.Query().Get("token")

	// Checked here, not only on submit. The token is not spent by
	// looking, so the form below still works; what this avoids is
	// someone clicking an old link, choosing a password, and learning
	// only then that they have to start again.
	dead := !s.sessions.ResetTokenUsable(token, s.now())

	title := "Choose a new password"
	if dead {
		title = "That link has expired"
	}
	render(w, r, "reset", passwordView{
		Title:      title,
		SchoolName: schoolName,
		Token:      token,
		Dead:       dead,
	})
}

func (s *Server) handleReset(w http.ResponseWriter, r *http.Request) {
	_, schoolName, _, _ := s.tenant()
	token := r.FormValue("token")
	password := r.FormValue("password")

	view := passwordView{SchoolName: schoolName, Token: token}

	if len(password) < minPasswordLength {
		view.Error = "Please choose a password of at least 8 characters."
		renderNamed(w, r, "reset-form", view, http.StatusUnprocessableEntity)
		return
	}

	userID, err := s.sessions.SpendResetToken(token, s.now())
	if err != nil {
		view.Error = "That reset link has expired or been used already. Please ask for a new one."
		renderNamed(w, r, "reset-form", view, http.StatusUnprocessableEntity)
		return
	}

	// Replaces the password and ends every session. If the reason for
	// resetting is that somebody else knows the old one, those sessions
	// are what actually needs taking away.
	if err := s.sessions.SetPassword(userID, password, s.now()); err != nil {
		slog.Error("could not set a password", "err", err)
		view.Error = "Couldn't change your password just now."
		renderNamed(w, r, "reset-form", view, http.StatusInternalServerError)
		return
	}

	hx.SeeOther(w, r, "/login?reset=1")
}
