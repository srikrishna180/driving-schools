package web

import (
	"github.com/srikrishna180/driving-schools/internal/auth"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func postPassword(t *testing.T, h http.Handler, c *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "/password", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(c)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Every role, not just the owner: the flow is the same whoever you are.
func TestEveryRoleCanChangeTheirOwnPassword(t *testing.T) {
	for _, who := range []struct{ name, email, page string }{
		{"the owner", "owner@owner.com", "/settings"},
		{"an instructor", "inst1@inst1.com", "/settings"},
		{"a learner", "user1@user1.com", "/my-account"},
	} {
		t.Run(who.name, func(t *testing.T) {
			s, h := testServer(t)
			givePassword(t, s, who.email, "123")
			cookie := signIn(t, s, who.email)

			// The card is on their page.
			r := httptest.NewRequest("GET", who.page, nil)
			r.AddCookie(cookie)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("%s got %d from %s", who.name, w.Code, who.page)
			}
			if !strings.Contains(w.Body.String(), "Change password") {
				t.Fatalf("%s has no way to change their password on %s", who.name, who.page)
			}

			// And it works.
			res := postPassword(t, h, cookie, url.Values{
				"current": {"123"}, "new": {"a-new-password"}, "confirm": {"a-new-password"},
			})
			if res.Code != http.StatusOK {
				t.Fatalf("%s: changing failed: %d %s", who.name, res.Code, res.Body.String())
			}
			if !s.sessions.HasPassword(userIDFor(t, s, who.email)) {
				t.Fatal("the credential disappeared")
			}
		})
	}
}

// Knowing the session is not knowing the password. A borrowed laptop
// must not be a way to take somebody's account.
func TestChangingNeedsTheCurrentPassword(t *testing.T) {
	s, h := testServer(t)
	givePassword(t, s, "owner@owner.com", "123")
	cookie := signIn(t, s, "owner@owner.com")

	w := postPassword(t, h, cookie, url.Values{
		"current": {"not-the-password"}, "new": {"a-new-password"}, "confirm": {"a-new-password"},
	})
	if w.Code < 400 {
		t.Fatalf("a wrong current password was accepted: %d", w.Code)
	}

	// The old one still works, so nothing was changed on the way.
	if c := signIn(t, s, "owner@owner.com"); c == nil {
		t.Fatal("the original password stopped working")
	}
}

func TestAMistypedConfirmationIsRefused(t *testing.T) {
	s, h := testServer(t)
	givePassword(t, s, "owner@owner.com", "123")
	w := postPassword(t, h, signIn(t, s, "owner@owner.com"), url.Values{
		"current": {"123"}, "new": {"a-new-password"}, "confirm": {"a-new-passwrod"},
	})
	if w.Code < 400 {
		t.Fatal("two different passwords were accepted")
	}
	if !strings.Contains(w.Body.String(), "match") {
		t.Error("the refusal does not say what went wrong")
	}
}

// Changing it is what locks out whoever knew the old one.
func TestChangingSignsOutEverywhereElse(t *testing.T) {
	s, h := testServer(t)
	givePassword(t, s, "owner@owner.com", "123")
	elsewhere := signIn(t, s, "owner@owner.com")
	here := signIn(t, s, "owner@owner.com")

	if w := postPassword(t, h, here, url.Values{
		"current": {"123"}, "new": {"a-new-password"}, "confirm": {"a-new-password"},
	}); w.Code != http.StatusOK {
		t.Fatalf("change failed: %d", w.Code)
	}

	r := httptest.NewRequest("GET", "/settings", nil)
	r.AddCookie(elsewhere)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code == http.StatusOK {
		t.Error("the other device is still signed in")
	}
}

// Signed out, this reaches nothing. There is no user id in the form, so
// there is nothing to tamper with either.
func TestChangingAPasswordNeedsASession(t *testing.T) {
	_, h := testServer(t)
	r := httptest.NewRequest("POST", "/password",
		strings.NewReader("current=123&new=a-new-password&confirm=a-new-password"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code == http.StatusOK {
		t.Errorf("a signed-out request changed something: %d", w.Code)
	}
}

// givePassword puts a known password on an account. The fixture's
// credential rows carry no password of their own.
func givePassword(t *testing.T, s *Server, email, password string) {
	t.Helper()
	id := userIDFor(t, s, email)
	res, err := s.db.Exec(
		`UPDATE account SET password = ? WHERE user_id = ? AND provider_id = 'credential'`,
		auth.HashPassword(password, "test-salt"), id)
	if err != nil {
		t.Fatalf("could not set a password: %v", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.db.Exec(`
			INSERT INTO account (id, account_id, provider_id, user_id, password,
			                     created_at, updated_at)
			VALUES (?, ?, 'credential', ?, ?, 0, 0)`,
			"acc_"+id, id, id, auth.HashPassword(password, "test-salt")); err != nil {
			t.Fatalf("could not create a credential: %v", err)
		}
	}
}

func userIDFor(t *testing.T, s *Server, email string) string {
	t.Helper()
	var id string
	if err := s.db.QueryRow(`SELECT id FROM user WHERE lower(email) = lower(?)`,
		email).Scan(&id); err != nil {
		t.Fatalf("no user %s: %v", email, err)
	}
	return id
}
