package web

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/hx"
	"github.com/srikrishna180/driving-schools/internal/invite"
)

type staffMember struct {
	ID          string
	Name        string
	Email       string
	Role        string
	Deactivated bool
}

type inviteView struct {
	Title      string
	SchoolName string
	Staff      Staff
	Nav        string
	Team       []staffMember
	Pending    []pendingInvite
	Message    string
	Error      string
}

type pendingInvite struct {
	Email string
	Role  string
}

// handleTeam lists staff and pending invitations.
//
// Owner-only: it shows colleagues' email addresses and lets somebody be
// given owner powers.
func (s *Server) handleTeam(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildTeamView(staffFrom(r), inviteView{})
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load the team.")
		return
	}
	s.renderApp(w, r, "team", view, "team")
}

func (s *Server) buildTeamView(st Staff, base inviteView) (inviteView, error) {
	_, schoolName, _, err := s.tenant()
	if err != nil {
		return base, err
	}
	base.Title = "Team"
	base.SchoolName = schoolName
	base.Staff = st
	base.Nav = "team"

	rows, err := s.db.Query(`
		SELECT id, name, email, role, deactivated_at IS NOT NULL
		FROM instructors WHERE tenant_id = ? ORDER BY role DESC, created_at`, st.TenantID)
	if err != nil {
		return base, err
	}
	for rows.Next() {
		var m staffMember
		if err := rows.Scan(&m.ID, &m.Name, &m.Email, &m.Role, &m.Deactivated); err != nil {
			rows.Close()
			return base, err
		}
		base.Team = append(base.Team, m)
	}
	rows.Close()

	// Outstanding invitations, so an owner can see who has been asked and
	// has not accepted — otherwise the only way to find out is to ask.
	rows, err = s.db.Query(`
		SELECT email, role FROM invitations
		WHERE tenant_id = ? AND accepted_at IS NULL ORDER BY created_at DESC`, st.TenantID)
	if err != nil {
		return base, err
	}
	defer rows.Close()
	for rows.Next() {
		var p pendingInvite
		if err := rows.Scan(&p.Email, &p.Role); err != nil {
			return base, err
		}
		base.Pending = append(base.Pending, p)
	}
	return base, rows.Err()
}

// handleInvite sends an invitation.
func (s *Server) handleInvite(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	address := strings.TrimSpace(r.FormValue("email"))
	role := r.FormValue("role")

	view := inviteView{}

	token, err := invite.Create(s.db, st.TenantID, address, role, st.ID, s.now())
	if err != nil {
		view.Error = err.Error()
	} else {
		_, schoolName, _, _ := s.tenant()
		view.Message = "Invitation sent to " + address + "."

		go s.mail.Send(detach(r), email.Message{
			To:      address,
			Subject: "You've been invited to join " + schoolName,
			Body: st.Name + " has invited you to join " + schoolName + " as an " + role + ".\n\n" +
				s.appURL + "/accept-invite?token=" + token + "\n\n" +
				"The link works once and expires in a week.\n",
		})
	}

	full, err := s.buildTeamView(st, view)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't reload the team.")
		return
	}
	renderNamed(w, r, "team", full, http.StatusOK)
}

type acceptView struct {
	Title      string
	SchoolName string
	Invitation invite.Invitation
	SignedIn   bool
	YourEmail  string
	Token      string
	Error      string
	// NeedsAccount is somebody invited who has no account yet: they set
	// a name and a password here. The alternative was the "create an
	// account" link this page used to show, which pointed at a /signup
	// route that did not exist, so a new instructor's only route in was
	// a 404.
	//
	// There is still no self-serve sign-up. This is reachable only with
	// a live invitation, and the address is the invitation's, not the
	// form's.
	NeedsAccount bool
}

// handleAcceptForm shows who an invitation is for, before anybody acts.
//
// Resolved without consuming it, so somebody who needs to sign in first
// does not burn the token on the way.
func (s *Server) handleAcceptForm(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	_, schoolName, _, _ := s.tenant()

	view := acceptView{Title: "Join the team", SchoolName: schoolName, Token: token}

	inv, err := invite.Resolve(s.db, token, s.now())
	if err != nil {
		view.Error = "That invitation has expired or been used already."
		render(w, r, "accept", view)
		return
	}
	view.Invitation = inv

	if user, err := s.sessions.FromRequest(r); err == nil {
		view.SignedIn = true
		view.YourEmail = user.Email
	} else {
		// Offer to set a password only when that address has no account.
		// Offering it to an address that does would make an invitation
		// token a way to take over somebody's existing account.
		view.NeedsAccount = !s.sessions.HasAccount(inv.Email)
	}

	render(w, r, "accept", view)
}

// handleAccept consumes an invitation.
func (s *Server) handleAccept(w http.ResponseWriter, r *http.Request) {
	token := r.FormValue("token")
	_, schoolName, _, _ := s.tenant()

	user, err := s.sessions.FromRequest(r)
	if err != nil {
		// Not signed in. If they sent a password they are the invited
		// person creating their account; otherwise send them to sign in.
		if pw := r.FormValue("password"); pw != "" {
			s.createAccountFromInvite(w, r, token, r.FormValue("name"), pw, schoolName)
			return
		}
		hx.SeeOther(w, r, "/login?returnTo=/accept-invite?token="+token)
		return
	}

	view := acceptView{Title: "Join the team", SchoolName: schoolName,
		Token: token, SignedIn: true, YourEmail: user.Email}

	// Identity comes from the session, never the form. The address the
	// invitation names is checked against the signed-in one inside Accept.
	if err := invite.Accept(s.db, token, user.ID, user.Email, s.now()); err != nil {
		switch {
		case err == invite.ErrWrongYou:
			view.Error = "That invitation was sent to a different email address. " +
				"Sign in as that person to accept it."
		default:
			view.Error = "That invitation has expired or been used already."
		}
		if inv, e := invite.Resolve(s.db, token, s.now()); e == nil {
			view.Invitation = inv
		}
		renderNamed(w, r, "accept", view, http.StatusUnprocessableEntity)
		return
	}

	slog.Info("invitation accepted", "user", user.ID)
	hx.SeeOther(w, r, "/dashboard")
}

// createAccountFromInvite is the only way an account is created with a
// password in this app, and it needs a live invitation to reach.
//
// The address comes from the invitation every time. The form supplies a
// display name and a password and nothing else that matters — otherwise
// anybody holding a token could create an account on somebody else's
// address, or reset the password on one that already exists.
func (s *Server) createAccountFromInvite(w http.ResponseWriter, r *http.Request,
	token, name, password, schoolName string) {

	view := acceptView{Title: "Join the team", SchoolName: schoolName, Token: token}

	inv, err := invite.Resolve(s.db, token, s.now())
	if err != nil {
		view.Error = "That invitation has expired or been used already."
		renderNamed(w, r, "accept", view, http.StatusUnprocessableEntity)
		return
	}
	view.Invitation = inv
	view.NeedsAccount = true

	if len(password) < minPasswordLength {
		view.Error = "Please choose a password of at least 8 characters."
		renderNamed(w, r, "accept", view, http.StatusUnprocessableEntity)
		return
	}
	if strings.TrimSpace(name) == "" {
		view.Error = "Please tell us your name — it is what learners see."
		renderNamed(w, r, "accept", view, http.StatusUnprocessableEntity)
		return
	}

	userID, err := s.sessions.CreateUserWithPassword(name, inv.Email, password, s.now())
	if errors.Is(err, auth.ErrEmailTaken) {
		// Raced, or they had an account all along. Signing in is the
		// right next step, and the invitation is still unused.
		hx.SeeOther(w, r, "/login?returnTo=/accept-invite?token="+token)
		return
	}
	if err != nil {
		slog.Error("could not create an invited account", "err", err)
		view.Error = "Couldn't set up your account just now."
		renderNamed(w, r, "accept", view, http.StatusInternalServerError)
		return
	}

	if err := s.sessions.Create(w, userID); err != nil {
		slog.Error("could not sign in a new staff member", "err", err)
		view.Error = "Your account was created — please sign in."
		renderNamed(w, r, "accept", view, http.StatusInternalServerError)
		return
	}

	// Only now is the token spent, and in the same transaction as the
	// instructor row, exactly as the signed-in path does it.
	if err := invite.Accept(s.db, token, userID, inv.Email, s.now()); err != nil {
		slog.Error("account made but invitation not accepted", "err", err)
		view.Error = "Your account is ready, but joining the team didn't finish. " +
			"Please ask for a fresh invitation."
		renderNamed(w, r, "accept", view, http.StatusInternalServerError)
		return
	}

	hx.SeeOther(w, r, "/dashboard")
}
