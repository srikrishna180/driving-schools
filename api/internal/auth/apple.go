package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Sign in with Apple.
//
// Three things make it unlike Google, and each has bitten somebody:
//
//  1. The "client secret" is not a secret Apple gives you. It is an ES256
//     JWT you sign yourself with a .p8 key, and Apple refuses anything
//     dated more than six months out. It therefore EXPIRES, silently, and
//     sign-in stops working on a day nobody changed anything.
//  2. Apple posts its callback back as a form (response_mode=form_post),
//     so the callback route must accept POST. A GET-only route 405s.
//  3. The person's name arrives ONCE, on first authorisation, in a `user`
//     form field — never again. Not capturing it then means never having
//     it.

// Apple is one deployment's configuration. Nil when not set up.
type Apple struct {
	// ServicesID is the client_id — the Services ID, NOT the App ID. They
	// look alike and only one works.
	ServicesID string
	TeamID     string
	KeyID      string
	// PrivateKey is the .p8 contents. Downloadable from Apple exactly once.
	PrivateKey  string
	RedirectURL string
	secret      []byte
}

func NewApple(servicesID, teamID, keyID, privateKey, redirectURL, secret string) *Apple {
	if servicesID == "" || teamID == "" || keyID == "" || privateKey == "" {
		// All four or nothing. A partially configured provider shows a
		// button that fails at Apple with an error only Apple can explain.
		return nil
	}
	return &Apple{servicesID, teamID, keyID, privateKey, redirectURL, []byte(secret)}
}

const (
	appleAuthURL  = "https://appleid.apple.com/auth/authorize"
	appleTokenURL = "https://appleid.apple.com/auth/token"
	// appleSecretLife is Apple's ceiling. Anything beyond it is rejected
	// at the token endpoint with an unhelpful message.
	appleSecretLife = 180 * 24 * time.Hour
)

// AuthURL starts the flow.
func (a *Apple) AuthURL(returnTo string) (string, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	payload := fmt.Sprintf("%x|%d|%s", nonce, time.Now().Unix(), returnTo)
	state := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + a.signState(payload)

	q := url.Values{
		"client_id":     {a.ServicesID},
		"redirect_uri":  {a.RedirectURL},
		"response_type": {"code"},
		"scope":         {"name email"},
		// Required when asking for name or email, and it is what makes the
		// callback a POST.
		"response_mode": {"form_post"},
		"state":         {state},
	}
	return appleAuthURL + "?" + q.Encode(), nil
}

func (a *Apple) signState(payload string) string {
	return hmacB64(a.secret, payload)
}

// VerifyState checks a returned state, exactly as the Google flow does.
func (a *Apple) VerifyState(state string) (string, bool) {
	encoded, sig, found := strings.Cut(state, ".")
	if !found {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", false
	}
	payload := string(raw)
	if !constantTimeEqual(sig, a.signState(payload)) {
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

// ClientSecret mints the ES256 JWT Apple expects in place of a secret.
//
// Regenerated per request rather than cached: it costs one signature, and
// caching a value that expires after six months is how it comes to expire
// unnoticed in production.
func (a *Apple) ClientSecret(now time.Time) (string, error) {
	key, err := parseP8(a.PrivateKey)
	if err != nil {
		return "", err
	}

	header := map[string]string{"alg": "ES256", "kid": a.KeyID, "typ": "JWT"}
	claims := map[string]any{
		"iss": a.TeamID,
		"iat": now.Unix(),
		"exp": now.Add(appleSecretLife).Unix(),
		"aud": "https://appleid.apple.com",
		// For web sign-in the subject is the Services ID, and it must
		// match the client_id sent alongside or Apple answers
		// invalid_client with no further detail.
		"sub": a.ServicesID,
	}

	h, _ := json.Marshal(header)
	c, _ := json.Marshal(claims)
	signingInput := base64.RawURLEncoding.EncodeToString(h) + "." +
		base64.RawURLEncoding.EncodeToString(c)

	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", err
	}

	// JWS wants the raw r||s pair, each left-padded to the curve size —
	// NOT the ASN.1 DER encoding Go's SignASN1 produces. Getting this
	// wrong fails with a signature error that says nothing about why.
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// parseP8 reads Apple's PKCS#8 private key.
func parseP8(contents string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(contents))
	if block == nil {
		return nil, errors.New("apple: the private key is not valid PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("apple: could not parse the private key: %w", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("apple: the private key is not an ECDSA key")
	}
	return key, nil
}

// AppleProfile is what Apple tells us about the person.
type AppleProfile struct {
	Sub           string
	Email         string
	EmailVerified bool
	// Name is present only on first authorisation, and only if the caller
	// passes along the `user` form field Apple posts alongside the code.
	Name string
}

// Exchange swaps the code for the person's identity.
func (a *Apple) Exchange(ctx context.Context, code string, now time.Time) (AppleProfile, error) {
	var p AppleProfile

	secret, err := a.ClientSecret(now)
	if err != nil {
		return p, err
	}

	form := url.Values{
		"client_id":     {a.ServicesID},
		"client_secret": {secret},
		"code":          {code},
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {a.RedirectURL},
	}

	req, err := http.NewRequestWithContext(ctx, "POST", appleTokenURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return p, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return p, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return p, fmt.Errorf("apple token exchange returned %d", res.StatusCode)
	}

	var token struct {
		IDToken string `json:"id_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&token); err != nil {
		return p, err
	}

	// The identity is inside the id_token; Apple has no userinfo endpoint.
	//
	// The signature is not re-verified here. OIDC permits that when the
	// token came straight from the token endpoint over TLS, which it did:
	// this response is Apple's, authenticated by their certificate, and
	// nothing untrusted has touched it. Verifying against their JWKS would
	// add a second network dependency on every sign-in to re-prove what
	// TLS already proved.
	return decodeIDToken(token.IDToken)
}

func decodeIDToken(idToken string) (AppleProfile, error) {
	var p AppleProfile

	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return p, errors.New("apple: the id_token is not a JWT")
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return p, fmt.Errorf("apple: could not decode the id_token: %w", err)
	}

	var claims struct {
		Sub   string `json:"sub"`
		Email string `json:"email"`
		// Apple sends this as a string "true"/"false" on some paths and a
		// bool on others, so it is read loosely rather than strictly.
		EmailVerified any `json:"email_verified"`
	}
	if err := json.Unmarshal(body, &claims); err != nil {
		return p, err
	}

	p.Sub = claims.Sub
	p.Email = strings.ToLower(claims.Email)
	switch v := claims.EmailVerified.(type) {
	case bool:
		p.EmailVerified = v
	case string:
		p.EmailVerified = v == "true"
	}
	return p, nil
}

// NameFromUserField reads the name Apple posts alongside the code.
//
// It arrives ONCE, on first authorisation, and never again. A person who
// signed in before this was handled has no name on record and Apple will
// not resend it.
func NameFromUserField(raw string) string {
	if raw == "" {
		return ""
	}
	var u struct {
		Name struct {
			FirstName string `json:"firstName"`
			LastName  string `json:"lastName"`
		} `json:"name"`
	}
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		return ""
	}
	return strings.TrimSpace(u.Name.FirstName + " " + u.Name.LastName)
}
