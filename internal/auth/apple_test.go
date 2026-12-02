package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
)

// testKey makes a throwaway P-256 key in Apple's .p8 shape.
func testKey(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func testApple(t *testing.T) *Apple {
	return NewApple("au.driveacademy.signin", "TEAM123456", "KEY1234567",
		testKey(t), "https://app.driveacademy.au/api/auth/callback/apple", "state-secret")
}

func TestAppleNeedsAllFourPiecesOrNone(t *testing.T) {
	// A partly configured provider shows a button that fails at Apple with
	// a message only Apple can explain.
	k := testKey(t)
	if NewApple("", "T", "K", k, "u", "s") != nil {
		t.Error("no Services ID should mean no provider")
	}
	if NewApple("S", "", "K", k, "u", "s") != nil {
		t.Error("no Team ID should mean no provider")
	}
	if NewApple("S", "T", "", k, "u", "s") != nil {
		t.Error("no Key ID should mean no provider")
	}
	if NewApple("S", "T", "K", "", "u", "s") != nil {
		t.Error("no private key should mean no provider")
	}
	if NewApple("S", "T", "K", k, "u", "s") == nil {
		t.Error("all four should give a provider")
	}
}

func TestTheClientSecretIsAValidES256JWT(t *testing.T) {
	a := testApple(t)
	secret, err := a.ClientSecret(time.Now())
	if err != nil {
		t.Fatalf("mint: %v", err)
	}

	parts := strings.Split(secret, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %q", secret)
	}

	var header map[string]string
	raw, _ := base64.RawURLEncoding.DecodeString(parts[0])
	json.Unmarshal(raw, &header)
	if header["alg"] != "ES256" {
		t.Errorf("alg = %q, want ES256", header["alg"])
	}
	if header["kid"] != "KEY1234567" {
		t.Errorf("kid = %q — Apple uses it to pick the key", header["kid"])
	}

	// Raw r||s, 64 bytes. Go's SignASN1 would give DER here, and Apple
	// rejects it with a signature error that explains nothing.
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("signature is not base64url: %v", err)
	}
	if len(sig) != 64 {
		t.Fatalf("signature is %d bytes, want 64 — DER encoding is the usual cause", len(sig))
	}
}

func TestTheClientSecretActuallyVerifies(t *testing.T) {
	a := testApple(t)
	secret, err := a.ClientSecret(time.Now())
	if err != nil {
		t.Fatal(err)
	}

	key, err := parseP8(a.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}

	parts := strings.Split(secret, ".")
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])

	r, s := new(big.Int), new(big.Int)
	r.SetBytes(sig[:32])
	s.SetBytes(sig[32:])

	if !ecdsa.Verify(&key.PublicKey, digest[:], r, s) {
		t.Fatal("the signature does not verify against its own key")
	}
}

func TestTheClaimsAreWhatAppleRequires(t *testing.T) {
	a := testApple(t)
	now := time.Now()
	secret, _ := a.ClientSecret(now)

	parts := strings.Split(secret, ".")
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])

	var claims struct {
		Iss string `json:"iss"`
		Sub string `json:"sub"`
		Aud string `json:"aud"`
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatal(err)
	}

	if claims.Iss != "TEAM123456" {
		t.Errorf("iss = %q, want the Team ID", claims.Iss)
	}
	// For web sign-in the subject is the Services ID, and it has to match
	// the client_id sent with it or Apple answers invalid_client.
	if claims.Sub != "au.driveacademy.signin" {
		t.Errorf("sub = %q, want the Services ID", claims.Sub)
	}
	if claims.Aud != "https://appleid.apple.com" {
		t.Errorf("aud = %q", claims.Aud)
	}

	// Apple refuses anything dated more than six months out.
	life := time.Duration(claims.Exp-claims.Iat) * time.Second
	if life > 180*24*time.Hour {
		t.Fatalf("life is %v, over Apple's six-month ceiling", life)
	}
	if life < 24*time.Hour {
		t.Fatalf("life is %v — short enough to expire mid-week", life)
	}
}

func TestAMalformedKeyIsAnErrorNotAPanic(t *testing.T) {
	for _, key := range []string{"", "not a pem", "-----BEGIN PRIVATE KEY-----\nbm90aGluZw==\n-----END PRIVATE KEY-----"} {
		a := NewApple("S", "T", "K", key, "u", "s")
		if a == nil {
			continue // empty key is refused at construction, which is right
		}
		if _, err := a.ClientSecret(time.Now()); err == nil {
			t.Errorf("a malformed key minted a secret: %q", key)
		}
	}
}

func TestAppleStateIsSignedLikeGoogles(t *testing.T) {
	a := testApple(t)
	url, err := a.AuthURL("/my-bookings")
	if err != nil {
		t.Fatal(err)
	}

	// response_mode=form_post is required when asking for name or email,
	// and it is why the callback route must accept POST.
	if !strings.Contains(url, "response_mode=form_post") {
		t.Error("response_mode=form_post is missing; the name and email scopes need it")
	}
	if !strings.Contains(url, "scope=name+email") {
		t.Error("scope is missing")
	}

	state := extractParam(t, url, "state")
	got, ok := a.VerifyState(state)
	if !ok {
		t.Fatal("our own state failed to verify")
	}
	if got != "/my-bookings" {
		t.Fatalf("returnTo = %q", got)
	}

	if _, ok := a.VerifyState("forged.signature"); ok {
		t.Fatal("a forged state verified")
	}
}

func TestTheNameIsReadFromApplesUserField(t *testing.T) {
	// It arrives once, on first authorisation, and never again. Missing it
	// means never having the person's name.
	got := NameFromUserField(`{"name":{"firstName":"Jordan","lastName":"Reilly"},"email":"j@x.com"}`)
	if got != "Jordan Reilly" {
		t.Errorf("got %q", got)
	}

	// Later sign-ins send nothing, which must not blow up.
	for _, raw := range []string{"", "{}", "not json", `{"name":{}}`} {
		if got := NameFromUserField(raw); got != "" {
			t.Errorf("NameFromUserField(%q) = %q, want empty", raw, got)
		}
	}
}

func TestTheIDTokenIsReadForIdentity(t *testing.T) {
	// Apple has no userinfo endpoint; the identity is inside the id_token.
	claims := base64.RawURLEncoding.EncodeToString([]byte(
		`{"sub":"001234.abc","email":"Jordan@Example.COM","email_verified":"true"}`))
	p, err := decodeIDToken("header." + claims + ".signature")
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if p.Sub != "001234.abc" {
		t.Errorf("sub = %q", p.Sub)
	}
	// Lowercased, so account linking matches regardless of how it arrived.
	if p.Email != "jordan@example.com" {
		t.Errorf("email = %q", p.Email)
	}
	// Apple sends this as a string on some paths and a bool on others.
	if !p.EmailVerified {
		t.Error("email_verified as the string \"true\" was not understood")
	}
}

func TestEmailVerifiedAsABoolIsAlsoUnderstood(t *testing.T) {
	claims := base64.RawURLEncoding.EncodeToString([]byte(
		`{"sub":"x","email":"a@b.com","email_verified":true}`))
	p, _ := decodeIDToken("h." + claims + ".s")
	if !p.EmailVerified {
		t.Fatal("a boolean email_verified was not understood")
	}
}

func TestAJunkIDTokenIsAnError(t *testing.T) {
	for _, tok := range []string{"", "notajwt", "a.b", "a.!!!.c"} {
		if _, err := decodeIDToken(tok); err == nil {
			t.Errorf("accepted %q", tok)
		}
	}
}
