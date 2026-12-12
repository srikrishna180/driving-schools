package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/store"
)

// CookieName is better-auth's, so a session created by either stack is
// honoured by the other while both are running.
const CookieName = "better-auth.session_token"

// SessionDuration matches the Max-Age better-auth sets.
const SessionDuration = 7 * 24 * time.Hour

// tokenAlphabet and tokenLength reproduce better-auth's session tokens:
// 32 characters of base64-ish alphabet.
const tokenAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
const tokenLength = 32

var ErrNoSession = errors.New("no session")

// User is who is signed in.
type User struct {
	ID    string
	Name  string
	Email string
}

// Manager reads and writes sessions.
type Manager struct {
	db     *store.DB
	secret []byte
	// Secure marks cookies for HTTPS only. Off in development, because a
	// Secure cookie is never sent over plain http and sign-in would appear
	// to succeed and then do nothing.
	Secure bool
	// Domain scopes the cookie to a parent domain, which is what lets one
	// login work across the marketing site and the app. Empty keeps it
	// host-only, the stricter default.
	Domain string
	Now    func() time.Time
}

func NewManager(db *store.DB, secret string) *Manager {
	return &Manager{db: db, secret: []byte(secret), Now: time.Now}
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// sign produces the cookie's signature half.
//
// The cookie is "<token>.<signature>". The signature is not what identifies
// the session — the token is, and it is looked up in the database — but it
// stops an attacker making the server do a lookup for a token it never
// issued.
func (m *Manager) sign(token string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(token))
	// Standard base64 with padding, which is what better-auth writes.
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// parseCookie splits a cookie value and verifies its signature.
func (m *Manager) parseCookie(value string) (string, bool) {
	token, sig, ok := strings.Cut(value, ".")
	if !ok || token == "" {
		return "", false
	}
	// Constant time, so a forged cookie cannot be refined by timing.
	if subtle.ConstantTimeCompare([]byte(sig), []byte(m.sign(token))) != 1 {
		return "", false
	}
	return token, true
}

// FromRequest resolves the signed-in user, or ErrNoSession.
func (m *Manager) FromRequest(r *http.Request) (User, error) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return User{}, ErrNoSession
	}

	token, ok := m.parseCookie(c.Value)
	if !ok {
		return User{}, ErrNoSession
	}

	var u User
	var expiresMs int64
	err = m.db.QueryRow(`
		SELECT u.id, u.name, u.email, s.expires_at
		FROM session s JOIN user u ON u.id = s.user_id
		WHERE s.token = ?`, token,
	).Scan(&u.ID, &u.Name, &u.Email, &expiresMs)

	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNoSession
	}
	if err != nil {
		return User{}, err
	}

	// better-auth stores epoch milliseconds, not seconds. Reading it as
	// seconds puts every expiry fifty thousand years out, so sessions would
	// never expire at all.
	if m.now().After(time.UnixMilli(expiresMs)) {
		return User{}, ErrNoSession
	}
	return u, nil
}

// Create starts a session and sets the cookie.
func (m *Manager) Create(w http.ResponseWriter, userID string) error {
	token, err := newToken()
	if err != nil {
		return err
	}
	id, err := newToken()
	if err != nil {
		return err
	}

	now := m.now()
	expires := now.Add(SessionDuration)

	_, err = m.db.Exec(`
		INSERT INTO session (id, token, user_id, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id, token, userID,
		expires.UnixMilli(), now.UnixMilli(), now.UnixMilli(),
	)
	if err != nil {
		return err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token + "." + m.sign(token),
		Path:     "/",
		Domain:   m.Domain,
		MaxAge:   int(SessionDuration.Seconds()),
		HttpOnly: true, // JavaScript must never be able to read it
		Secure:   m.Secure,
		SameSite: m.sameSite(),
	})
	return nil
}

// sameSite picks the strictest setting that still works.
//
// Lax for a single host. None is required only when the cookie is sent from
// another origin — the marketing site calling this app — and browsers refuse
// SameSite=None unless the cookie is also Secure.
func (m *Manager) sameSite() http.SameSite {
	if m.Domain != "" && m.Secure {
		return http.SameSiteNoneMode
	}
	return http.SameSiteLaxMode
}

// Destroy ends the session behind a request and clears the cookie.
func (m *Manager) Destroy(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		if token, ok := m.parseCookie(c.Value); ok {
			// Deleted, not just expired: a stolen cookie must stop working
			// the moment someone signs out.
			m.db.Exec("DELETE FROM session WHERE token = ?", token)
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		Domain:   m.Domain,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.Secure,
		SameSite: m.sameSite(),
	})
}

// DestroyAllFor ends every session a user has.
//
// Changing a password defaults to this: if the reason for changing it is
// that somebody else knows the old one, revoking their sessions is the part
// that actually locks them out.
func (m *Manager) DestroyAllFor(userID string) error {
	_, err := m.db.Exec("DELETE FROM session WHERE user_id = ?", userID)
	return err
}

// randIndex returns a uniformly random value in [0, n).
func randIndex(n int) (int64, error) {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, err
	}
	return v.Int64(), nil
}

// newToken returns a random session token.
func newToken() (string, error) {
	max := big.NewInt(int64(len(tokenAlphabet)))
	out := make([]byte, tokenLength)
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = tokenAlphabet[n.Int64()]
	}
	return string(out), nil
}

/* ------------------------------------------------------------ app tokens */

// AppSessionDuration is how long a phone stays signed in.
//
// Longer than the web's week on purpose: a browser session ending is a
// minor annoyance, but an app that logs you out while you are standing
// beside a car with a learner waiting is a broken tool. Thirty days, and
// every use pushes it out again, so an app opened regularly never expires
// at all.
const AppSessionDuration = 30 * 24 * time.Hour

// CreateToken starts a session and returns its token instead of setting a
// cookie.
//
// It writes to the same `session` table the browser uses, which is the
// point: revoking sessions after a password change has to reach the phone
// too, and DestroyAllFor already does that. A separate token table would
// be a second thing to remember to clear.
func (m *Manager) CreateToken(userID string) (string, time.Time, error) {
	token, err := newToken()
	if err != nil {
		return "", time.Time{}, err
	}
	id, err := newToken()
	if err != nil {
		return "", time.Time{}, err
	}

	now := m.now()
	expires := now.Add(AppSessionDuration)

	_, err = m.db.Exec(`
		INSERT INTO session (id, token, user_id, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id, token, userID,
		expires.UnixMilli(), now.UnixMilli(), now.UnixMilli(),
	)
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

// FromBearer resolves the user behind an Authorization: Bearer header.
//
// No cookie and no signature: the header is not sent automatically by
// anything, so the CSRF reasoning that makes the web cookie worth signing
// does not apply. The token is the credential and is looked up directly.
func (m *Manager) FromBearer(r *http.Request) (User, error) {
	h := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || token == "" {
		return User{}, ErrNoSession
	}

	var u User
	var expiresMs int64
	err := m.db.QueryRow(`
		SELECT u.id, u.name, u.email, s.expires_at
		FROM session s JOIN user u ON u.id = s.user_id
		WHERE s.token = ?`, token,
	).Scan(&u.ID, &u.Name, &u.Email, &expiresMs)

	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNoSession
	}
	if err != nil {
		return User{}, err
	}
	if m.now().After(time.UnixMilli(expiresMs)) {
		return User{}, ErrNoSession
	}
	return u, nil
}

// TouchToken pushes a token's expiry back out to the full window.
//
// Called on use, so an app in regular use never signs its owner out; one
// left alone for a month does, which is the point of an expiry.
func (m *Manager) TouchToken(token string) {
	now := m.now()
	m.db.Exec(`UPDATE session SET expires_at = ?, updated_at = ? WHERE token = ?`,
		now.Add(AppSessionDuration).UnixMilli(), now.UnixMilli(), token)
}

// RevokeToken ends one app session.
func (m *Manager) RevokeToken(token string) error {
	_, err := m.db.Exec("DELETE FROM session WHERE token = ?", token)
	return err
}

// BearerToken pulls the raw token out of a request, for Touch and Revoke.
func BearerToken(r *http.Request) string {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token
}
