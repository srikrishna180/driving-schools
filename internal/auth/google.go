package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/store"
)

// Sign in with Google.
//
// Opt-in per deployment: a clone with no credentials never shows a button
// that would die at the redirect. The rows this writes match better-auth's
// shape exactly — provider_id 'google' in the account table — so an account
// linked by either stack is recognised by the other.

// Google is one provider's configuration. Zero value means "not configured",
// which is what a clone without a Google project has.
type Google struct {
	ClientID     string
	ClientSecret string
	// RedirectURL must match what is registered in the Google console,
	// character for character, including the scheme.
	RedirectURL string
	// Secret signs the state parameter.
	secret []byte
}

func NewGoogle(clientID, clientSecret, redirectURL, secret string) *Google {
	if clientID == "" || clientSecret == "" {
		// Both or neither. A half-configured provider fails at the redirect
		// with an error only Google can explain.
		return nil
	}
	return &Google{clientID, clientSecret, redirectURL, []byte(secret)}
}

const (
	googleAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL = "https://oauth2.googleapis.com/token"
	googleUserURL  = "https://www.googleapis.com/oauth2/v3/userinfo"
)

// stateLifetime bounds how long a sign-in may take. Long enough for someone
// to pick an account and type a password, short enough that a state captured
// from a shoulder-surfed URL is useless later.
const stateLifetime = 10 * time.Minute

// AuthURL starts the flow.
//
// The state parameter carries where to return to and is signed, so this is
// also the CSRF defence: a callback arriving with a state this server did
// not sign is somebody else's login being fed to us.
func (g *Google) AuthURL(returnTo string) (string, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}

	payload := fmt.Sprintf("%x|%d|%s", nonce, time.Now().Unix(), returnTo)
	state := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + g.signState(payload)

	q := url.Values{
		"client_id":     {g.ClientID},
		"redirect_uri":  {g.RedirectURL},
		"response_type": {"code"},
		"scope":         {"openid email profile"},
		"state":         {state},
		// Ask Google to pick an account rather than silently reusing one:
		// a shared computer should not sign the last person back in.
		"prompt": {"select_account"},
	}
	return googleAuthURL + "?" + q.Encode(), nil
}

func (g *Google) signState(payload string) string {
	return hmacB64(g.secret, payload)
}

// hmacB64 signs a value for a state parameter. Shared by both providers so
// the two cannot drift apart on something security-relevant.
func hmacB64(secret []byte, payload string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// constantTimeEqual compares two signatures without leaking by timing.
func constantTimeEqual(a, b string) bool {
	return hmac.Equal([]byte(a), []byte(b))
}

// VerifyState checks a returned state and recovers where to go next.
func (g *Google) VerifyState(state string) (returnTo string, ok bool) {
	encoded, sig, found := strings.Cut(state, ".")
	if !found {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", false
	}
	payload := string(raw)
	if !hmac.Equal([]byte(sig), []byte(g.signState(payload))) {
		return "", false
	}

	parts := strings.SplitN(payload, "|", 3)
	if len(parts) != 3 {
		return "", false
	}

	var issued int64
	if _, err := fmt.Sscanf(parts[1], "%d", &issued); err != nil {
		return "", false
	}
	if time.Since(time.Unix(issued, 0)) > stateLifetime {
		return "", false
	}
	return parts[2], true
}

// GoogleProfile is what the provider tells us about the person.
type GoogleProfile struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// Exchange swaps the authorisation code for the person's profile.
func (g *Google) Exchange(ctx context.Context, code string) (GoogleProfile, error) {
	var profile GoogleProfile

	form := url.Values{
		"code":          {code},
		"client_id":     {g.ClientID},
		"client_secret": {g.ClientSecret},
		"redirect_uri":  {g.RedirectURL},
		"grant_type":    {"authorization_code"},
	}

	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(ctx, "POST", googleTokenURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return profile, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	res, err := client.Do(req)
	if err != nil {
		return profile, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return profile, fmt.Errorf("google token exchange returned %d", res.StatusCode)
	}

	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&token); err != nil {
		return profile, err
	}

	req, err = http.NewRequestWithContext(ctx, "GET", googleUserURL, nil)
	if err != nil {
		return profile, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)

	res, err = client.Do(req)
	if err != nil {
		return profile, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return profile, fmt.Errorf("google userinfo returned %d", res.StatusCode)
	}

	err = json.NewDecoder(res.Body).Decode(&profile)
	return profile, err
}

// ErrEmailNotVerified means Google has not confirmed the address.
var ErrEmailNotVerified = errors.New("google has not verified that email address")

// LinkOrCreateUser resolves a Google profile to a user id.
//
// Account linking is on, because Google verifies the email itself. Somebody
// who booked with a password and later taps "Continue with Google" on the
// same address must land in the same account — without this they get a
// second, empty one and their bookings appear to have vanished.
//
// It is also why the verified flag is enforced: linking on an unverified
// address would let anyone who can create a Google account claiming
// someone's email walk into that person's bookings.
func LinkOrCreateUser(db *store.DB, p GoogleProfile, newID func() string) (string, error) {
	if !p.EmailVerified {
		return "", ErrEmailNotVerified
	}
	email := strings.ToLower(strings.TrimSpace(p.Email))
	if email == "" || p.Sub == "" {
		return "", errors.New("google returned an incomplete profile")
	}

	// Already linked: the same Google account signing in again.
	var userID string
	err := db.QueryRow(
		"SELECT user_id FROM account WHERE provider_id = 'google' AND account_id = ?", p.Sub,
	).Scan(&userID)
	if err == nil {
		return userID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	now := time.Now().UnixMilli()

	err = db.Tx(func(tx *sql.Tx) error {
		// An existing account on the same verified address: link, do not
		// duplicate.
		err := tx.QueryRow("SELECT id FROM user WHERE lower(email) = ?", email).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			userID = newID()
			if _, err := tx.Exec(`
				INSERT INTO user (id, name, email, email_verified, image, created_at, updated_at)
				VALUES (?, ?, ?, 1, ?, ?, ?)`,
				userID, p.Name, email, nullString(p.Picture), now, now,
			); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}

		_, err = tx.Exec(`
			INSERT INTO account (id, account_id, provider_id, user_id, created_at, updated_at)
			VALUES (?, ?, 'google', ?, ?, ?)`,
			newID(), p.Sub, userID, now, now,
		)
		return err
	})

	return userID, err
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
