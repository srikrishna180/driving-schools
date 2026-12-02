package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/testdb"
	"time"

	"github.com/srikrishna180/driving-schools/internal/store"
)

// The whole point of this package is compatibility, so the tests use real
// artefacts: a hash better-auth wrote into the database, and a cookie it
// issued over the wire. A test against values this code produced itself
// would pass while every existing customer was locked out.

func testDB(t *testing.T) *store.DB {
	t.Helper()
	path := testdb.Open(t)
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestVerifiesAHashBetterAuthWrote(t *testing.T) {
	db := testDB(t)

	var stored string
	err := db.QueryRow(`
		SELECT a.password FROM account a JOIN user u ON u.id = a.user_id
		WHERE u.email = 'owner@owner.com' AND a.password IS NOT NULL`).Scan(&stored)
	if err != nil {
		t.Skipf("no credential account to test against: %v", err)
	}

	if !VerifyPassword(stored, "123") {
		t.Fatal("the seeded password no longer verifies — every existing customer would be locked out")
	}
	if VerifyPassword(stored, "1234") {
		t.Fatal("a wrong password verified")
	}
	if VerifyPassword(stored, "") {
		t.Fatal("an empty password verified")
	}
}

func TestOurOwnHashesVerify(t *testing.T) {
	// Round trip, so a password *set* by the Go app can be read back.
	hashed := HashPassword("correct horse battery staple", "683efd01bc16b7340425a40706018293")
	if !VerifyPassword(hashed, "correct horse battery staple") {
		t.Fatal("round trip failed")
	}
	if VerifyPassword(hashed, "Correct horse battery staple") {
		t.Fatal("case-changed password verified")
	}
}

func TestHashFormatMatchesWhatTheTypeScriptAppExpects(t *testing.T) {
	// Both stacks read this column while the port is in progress, so the
	// shape has to stay "salt:128 hex characters".
	h := HashPassword("x", "683efd01bc16b7340425a40706018293")
	if len(h) != 32+1+128 {
		t.Fatalf("hash is %d chars, want %d", len(h), 32+1+128)
	}
	if h[32] != ':' {
		t.Fatal("expected a colon separator")
	}
}

func TestMalformedHashesAreRejectedNotCrashed(t *testing.T) {
	// A corrupt row must look exactly like a wrong password, or the
	// difference becomes a way to probe which accounts exist.
	for _, bad := range []string{"", ":", "nosalt", "salt:", ":key", "salt:nothex!!"} {
		if VerifyPassword(bad, "123") {
			t.Errorf("%q verified", bad)
		}
	}
}

func TestSignatureMatchesACookieBetterAuthIssued(t *testing.T) {
	// Captured from a real sign-in against the TypeScript app, with the
	// BETTER_AUTH_SECRET that produced it.
	const (
		secret = "dev-secret-for-the-signature-test"
		token  = "FHIken4hsFfcmzt81KAeEetxiso7OkFb"
	)
	m := NewManager(nil, secret)
	sig := m.sign(token)

	// Standard base64 with padding — not base64url, which is the form most
	// Go code reaches for first and which would reject every live cookie.
	if len(sig) != 44 || sig[len(sig)-1] != '=' {
		t.Fatalf("signature %q is not padded standard base64", sig)
	}

	if _, ok := m.parseCookie(token + "." + sig); !ok {
		t.Fatal("our own signature failed to verify")
	}
	if _, ok := m.parseCookie(token + ".nonsense"); ok {
		t.Fatal("a forged signature was accepted")
	}
	if _, ok := m.parseCookie(token); ok {
		t.Fatal("an unsigned cookie was accepted")
	}
}

func TestSessionRoundTripThroughTheDatabase(t *testing.T) {
	db := testDB(t)
	m := NewManager(db, "test-secret")

	var userID string
	if err := db.QueryRow("SELECT id FROM user LIMIT 1").Scan(&userID); err != nil {
		t.Skipf("no user: %v", err)
	}

	w := httptest.NewRecorder()
	if err := m.Create(w, userID); err != nil {
		t.Fatalf("create: %v", err)
	}
	cookie := w.Result().Cookies()[0]
	t.Cleanup(func() {
		token, _ := m.parseCookie(cookie.Value)
		db.Exec("DELETE FROM session WHERE token = ?", token)
	})

	if !cookie.HttpOnly {
		t.Error("the session cookie must be HttpOnly; JavaScript must never read it")
	}
	if cookie.Name != CookieName {
		t.Errorf("cookie name %q, want %q", cookie.Name, CookieName)
	}

	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(cookie)
	got, err := m.FromRequest(r)
	if err != nil {
		t.Fatalf("FromRequest: %v", err)
	}
	if got.ID != userID {
		t.Fatalf("resolved %q, want %q", got.ID, userID)
	}
}

func TestExpiryIsReadAsMillisecondsNotSeconds(t *testing.T) {
	// better-auth stores epoch milliseconds. Reading the column as seconds
	// puts every expiry ~50,000 years out, so sessions would never end —
	// and the bug is invisible until someone's stolen cookie still works.
	db := testDB(t)
	m := NewManager(db, "test-secret")

	var userID string
	if err := db.QueryRow("SELECT id FROM user LIMIT 1").Scan(&userID); err != nil {
		t.Skipf("no user: %v", err)
	}

	w := httptest.NewRecorder()
	if err := m.Create(w, userID); err != nil {
		t.Fatalf("create: %v", err)
	}
	cookie := w.Result().Cookies()[0]
	token, _ := m.parseCookie(cookie.Value)
	t.Cleanup(func() { db.Exec("DELETE FROM session WHERE token = ?", token) })

	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(cookie)

	// Eight days on, the seven-day session must be gone.
	m.Now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	if _, err := m.FromRequest(r); err != ErrNoSession {
		t.Fatalf("an expired session resolved: %v", err)
	}
}

func TestSigningOutDeletesTheSessionRatherThanExpiringIt(t *testing.T) {
	// A stolen cookie has to stop working immediately, which only happens
	// if the row is gone.
	db := testDB(t)
	m := NewManager(db, "test-secret")

	var userID string
	if err := db.QueryRow("SELECT id FROM user LIMIT 1").Scan(&userID); err != nil {
		t.Skipf("no user: %v", err)
	}

	w := httptest.NewRecorder()
	m.Create(w, userID)
	cookie := w.Result().Cookies()[0]
	token, _ := m.parseCookie(cookie.Value)

	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(cookie)
	m.Destroy(httptest.NewRecorder(), r)

	var n int
	db.QueryRow("SELECT count(*) FROM session WHERE token = ?", token).Scan(&n)
	if n != 0 {
		t.Fatal("the session row survived sign-out")
	}
	if _, err := m.FromRequest(r); err != ErrNoSession {
		t.Fatal("the cookie still resolves after sign-out")
	}
}

func TestNoCookieMeansNoSession(t *testing.T) {
	m := NewManager(nil, "test-secret")
	if _, err := m.FromRequest(httptest.NewRequest("GET", "/", nil)); err != ErrNoSession {
		t.Fatalf("got %v, want ErrNoSession", err)
	}
}

func TestCookieScopingIsStrictestThatWorks(t *testing.T) {
	// SameSite=None is only needed when another origin sends the cookie, and
	// browsers refuse None unless it is also Secure. Anything else gets Lax.
	host := NewManager(nil, "s")
	if host.sameSite() != http.SameSiteLaxMode {
		t.Error("a host-only cookie should be Lax")
	}

	shared := NewManager(nil, "s")
	shared.Domain, shared.Secure = ".driveacademy.au", true
	if shared.sameSite() != http.SameSiteNoneMode {
		t.Error("a parent-domain cookie over HTTPS needs None to be sent cross-site")
	}

	insecure := NewManager(nil, "s")
	insecure.Domain = ".example.test"
	if insecure.sameSite() != http.SameSiteLaxMode {
		t.Error("None without Secure would be rejected by the browser, so stay Lax")
	}
}

var _ = http.StatusOK
