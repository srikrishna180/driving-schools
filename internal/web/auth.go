package web

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

// Signing in.
//
// Identity always comes from the session, never from the request body. An
// endpoint that trusts a posted user id lets any signed-in person act as
// somebody else, which is a bug this app has already had once.

type loginView struct {
	Title      string
	SchoolName string
	Error      string
	Email      string
	ReturnTo   string
	// Google mirrors whether the provider is configured, so the page never
	// shows a button that cannot work.
	Google bool
	// Removed explains why somebody who signed in perfectly well cannot
	// reach the dashboard any more.
	Removed bool
	// StaffUsedGoogle explains a refusal that would otherwise look like a
	// bug: the Google button is for learners, and a staff address was put
	// through it. Without a word on the page they land back on the form
	// with no idea why.
	StaffUsedGoogle bool
	// PasswordReset confirms the reset actually took. Finishing the form
	// redirected here with ?reset=1 and nothing read it, so somebody who
	// had just set a new password landed on a bare login form with no
	// sign it had worked — and no way to tell that from a failure.
	PasswordReset bool
}

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	_, schoolName, _, _ := s.tenant()
	removed := r.URL.Query().Get("removed") != ""
	resetDone := r.URL.Query().Get("reset") != ""

	// Somebody already signed in goes where they actually belong. Sending
	// everyone to /dashboard put a removed instructor in a loop: the
	// dashboard bounced them here, here bounced them back, and the
	// browser gave up with "too many redirects" instead of ever showing
	// the explanation this page exists to give.
	if user, err := s.sessions.FromRequest(r); err == nil {
		if dest := s.whereInsteadOfStaff(user.ID, r.URL.Path); dest != removedDestination {
			if s.isActiveStaff(user.ID) {
				hx.SeeOther(w, r, "/dashboard")
			} else {
				hx.SeeOther(w, r, dest)
			}
			return
		}
		// A removed instructor. Stay here and say so.
		removed = true
	}

	render(w, r, "login", loginView{
		Title:           "Log in",
		SchoolName:      schoolName,
		ReturnTo:        r.URL.Query().Get("returnTo"),
		Google:          s.google != nil,
		Removed:         removed,
		PasswordReset:   resetDone,
		StaffUsedGoogle: r.URL.Query().Get("staff") != "",
	})
}

// isActiveStaff is the same question requireStaff asks.
func (s *Server) isActiveStaff(userID string) bool {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM instructors
	               WHERE user_id = ? AND deactivated_at IS NULL`, userID).Scan(&n)
	return n > 0
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	password := r.FormValue("password")
	returnTo := safeReturnTo(r.FormValue("returnTo"))

	_, schoolName, _, _ := s.tenant()
	reject := func(msg string) {
		// Deliberately the same message whether the address is unknown or
		// the password is wrong. Saying which would turn this form into a
		// way to discover who has an account.
		renderNamed(w, r, "login-form", loginView{
			SchoolName: schoolName, Error: msg, Email: email,
			ReturnTo: returnTo, Google: s.google != nil,
		}, http.StatusUnauthorized)
	}

	if email == "" || password == "" {
		reject("Enter your email address and password.")
		return
	}

	// Throttled per address: without this the form is an offline password
	// guesser with unlimited attempts.
	if !s.loginLimiter.allow(email, s.now()) {
		reject("Too many attempts. Please wait a minute and try again.")
		return
	}

	var userID, stored string
	err := s.db.QueryRow(`
		SELECT u.id, a.password
		FROM user u JOIN account a ON a.user_id = u.id
		WHERE lower(u.email) = ? AND a.provider_id = 'credential'
		  AND a.password IS NOT NULL`, email,
	).Scan(&userID, &stored)

	if errors.Is(err, sql.ErrNoRows) {
		// Hash anyway, against a throwaway value. Returning immediately for
		// an unknown address makes the response measurably faster, and that
		// timing difference is itself an account-existence oracle.
		auth.VerifyPassword("0000000000000000000000000000000f:"+strings.Repeat("0", 128), password)
		reject("That email or password isn't right.")
		return
	}
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't sign you in just now.")
		return
	}

	if !auth.VerifyPassword(stored, password) {
		reject("That email or password isn't right.")
		return
	}

	if err := s.sessions.Create(w, userID); err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't start your session.")
		return
	}
	s.loginLimiter.reset(email)

	hx.SeeOther(w, r, s.afterLogin(userID, returnTo))
}

// afterLogin picks the page to land on.
//
// An explicit returnTo wins: somebody who clicked "sign in" from a booking
// page meant to go back to it. With none, the destination depends on who
// they are — staff want today's lessons, a learner wants their bookings,
// and neither wants the marketing homepage they just came from.
//
// This used to lean on "/" routing by role, which it never did: handleHome
// was written for the job but never registered, so "/" served the brochure
// and every sign-in ended there.
func (s *Server) afterLogin(userID, returnTo string) string {
	if returnTo != "" {
		return returnTo
	}
	return s.homeFor(userID)
}

// homeFor is the signed-in landing page for one user.
//
// Deactivated staff are excluded deliberately: a removed instructor sent to
// /dashboard is bounced to /login, and signing in sends them to / again —
// the redirect loop this app has hit before.
func (s *Server) homeFor(userID string) string {
	var staff int
	s.db.QueryRow(`SELECT count(*) FROM instructors
	               WHERE user_id = ? AND deactivated_at IS NULL`, userID).Scan(&staff)
	if staff > 0 {
		return "/dashboard"
	}
	return "/my-bookings"
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.sessions.Destroy(w, r)
	// Signing out lands on the booking page, not the login form: dropping
	// someone on a login page reads as "sign in again", the opposite of
	// what they asked for.
	hx.SeeOther(w, r, "/book")
}

// safeReturnTo keeps a post-login redirect inside this site.
//
// An open redirect here is a phishing primitive: a link that logs someone in
// and then lands them on a lookalike site carries this app's credibility.
// An empty result means "nowhere in particular was asked for", which lets
// the caller choose by role rather than guessing a page that suits nobody.
func safeReturnTo(v string) string {
	if v == "" || !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") {
		return ""
	}
	return v
}

/* ------------------------------------------------------------ throttling */

// limiter counts recent failures per key, in memory.
//
// In memory is the right scope here: this app runs as one process against
// one SQLite file, so there is nowhere else for the count to live, and a
// restart clearing it is an acceptable cost.
type limiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	max      int
	window   time.Duration
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{attempts: map[string][]time.Time{}, max: max, window: window}
}

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-l.window)
	kept := l.attempts[key][:0]
	for _, t := range l.attempts[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}

	if len(kept) >= l.max {
		l.attempts[key] = kept
		return false
	}
	l.attempts[key] = append(kept, now)
	return true
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}
