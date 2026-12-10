package auth

import (
	"strings"
	"testing"
)

func google() *Google {
	return NewGoogle("client-id", "client-secret",
		"https://app.driveacademy.au/api/auth/callback/google", "state-secret")
}

func TestAProviderWithNoCredentialsIsNil(t *testing.T) {
	// Both or neither. A half-configured provider shows a button that dies
	// at the redirect with an error only Google can explain.
	if NewGoogle("", "", "u", "s") != nil {
		t.Error("no credentials should mean no provider")
	}
	if NewGoogle("id", "", "u", "s") != nil {
		t.Error("a client id with no secret should mean no provider")
	}
	if NewGoogle("", "secret", "u", "s") != nil {
		t.Error("a secret with no client id should mean no provider")
	}
	if NewGoogle("id", "secret", "u", "s") == nil {
		t.Error("both set should give a provider")
	}
}

func TestAuthURLAsksForWhatWeNeedAndNoMore(t *testing.T) {
	url, err := google().AuthURL("/dashboard")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"accounts.google.com",
		"client_id=client-id",
		"response_type=code",
		"scope=openid+email+profile",
		// A shared computer should not silently sign the last person back in.
		"prompt=select_account",
	} {
		if !strings.Contains(url, want) {
			t.Errorf("auth URL missing %q", want)
		}
	}
}

func TestStateRoundTripsThroughTheRedirect(t *testing.T) {
	g := google()
	url, _ := g.AuthURL("/bookings?q=jordan")

	state := extractParam(t, url, "state")
	got, ok := g.VerifyState(state)
	if !ok {
		t.Fatal("our own state failed to verify")
	}
	if got != "/bookings?q=jordan" {
		t.Fatalf("returnTo = %q", got)
	}
}

func TestAStateWeDidNotSignIsRejected(t *testing.T) {
	// This is the CSRF defence: a callback carrying a state this server
	// never issued is somebody else's login being replayed at us.
	g := google()

	for _, bad := range []string{
		"",
		"nodot",
		"YWJj.wrongsignature",
		"....",
	} {
		if _, ok := g.VerifyState(bad); ok {
			t.Errorf("accepted a forged state %q", bad)
		}
	}
}

func TestAStateSignedWithADifferentSecretIsRejected(t *testing.T) {
	url, _ := google().AuthURL("/dashboard")
	state := extractParam(t, url, "state")

	other := NewGoogle("client-id", "client-secret", "u", "a-different-secret")
	if _, ok := other.VerifyState(state); ok {
		t.Fatal("a state signed with another secret verified")
	}
}

func TestUnverifiedEmailIsRefused(t *testing.T) {
	// Linking on an unverified address would let anyone who can create a
	// Google account claiming someone's email walk into their bookings.
	_, err := LinkOrCreateUser(nil, GoogleProfile{
		Sub: "123", Email: "someone@example.com", EmailVerified: false,
	}, func() string { return "id" })

	if err != ErrEmailNotVerified {
		t.Fatalf("got %v, want ErrEmailNotVerified", err)
	}
}

func extractParam(t *testing.T, rawURL, key string) string {
	t.Helper()
	_, query, _ := strings.Cut(rawURL, "?")
	for _, pair := range strings.Split(query, "&") {
		k, v, _ := strings.Cut(pair, "=")
		if k == key {
			return unescape(v)
		}
	}
	t.Fatalf("no %s in %s", key, rawURL)
	return ""
}

// unescape handles the few characters AuthURL's encoding produces.
func unescape(v string) string {
	return strings.NewReplacer("%2F", "/", "%3F", "?", "%3D", "=", "%7C", "|", "+", " ").Replace(v)
}
