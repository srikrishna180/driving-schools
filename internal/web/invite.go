package web

import (
	"log/slog"
	"net/http"
	"strings"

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
	}

	render(w, r, "accept", view)
}

// handleAccept consumes an invitation.
func (s *Server) handleAccept(w http.ResponseWriter, r *http.Request) {
	token := r.FormValue("token")
	_, schoolName, _, _ := s.tenant()

	user, err := s.sessions.FromRequest(r)
	if err != nil {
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
