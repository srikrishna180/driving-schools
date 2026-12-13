package web

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A redirect that sets a parameter nobody reads is silence with extra
// steps. Both of these shipped that way: the handler promised the next
// page would explain what happened, and the next page never looked.
//
// This test is deliberately a sweep rather than two assertions —
// the bug is a class, not an incident, and the next one will be added
// the same way.
func TestEveryRedirectParameterIsActuallyRead(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	cases := []struct {
		name string
		path string
		want string
	}{
		{
			// Money has left the business and the list looks identical
			// afterwards — the row keeps its price, only the button goes.
			name: "a refund says so, with the amount",
			path: "/bookings?refunded=70.00",
			want: "Refunded $70.00",
		},
		{
			name: "taking a booking says so",
			path: "/bookings?taken=1",
			want: "Booking taken",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", c.path, nil)
			r.AddCookie(owner)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)

			if !strings.Contains(w.Body.String(), c.want) {
				t.Errorf("%s produced no %q on the page", c.path, c.want)
			}
		})
	}
}

// Somebody who has just been locked out is exactly the person who needs
// telling that the new password saved. The reset form redirected here
// with ?reset=1 and the login page never read it.
func TestFinishingAPasswordResetIsConfirmed(t *testing.T) {
	_, h := testServer(t)

	r := httptest.NewRequest("GET", "/login?reset=1", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	body := w.Body.String()
	if !strings.Contains(body, "password has been changed") {
		t.Error("the login page said nothing about the reset that just happened")
	}

	// And it is not shown to everyone who ever visits the login page.
	r2 := httptest.NewRequest("GET", "/login", nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, r2)
	if strings.Contains(w2.Body.String(), "password has been changed") {
		t.Error("a plain visit to the login page claimed a password had changed")
	}
}

// A nonsense amount must not reach the page as a nonsense sentence, and
// must not be a way to write arbitrary text into it either.
func TestARubbishRefundAmountStillReadsSensibly(t *testing.T) {
	s, h := testServer(t)
	owner := signIn(t, s, "owner@owner.com")

	for _, bad := range []string{"abc", "-5", "0", "<script>x</script>"} {
		r := httptest.NewRequest("GET", "/bookings?refunded="+url.QueryEscape(bad), nil)
		r.AddCookie(owner)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()

		if !strings.Contains(body, "Refunded") {
			t.Errorf("%q produced no confirmation at all", bad)
		}
		if strings.Contains(body, "<script>x</script>") {
			t.Errorf("%q was written into the page unescaped", bad)
		}
		if strings.Contains(body, "$-5") || strings.Contains(body, "Refunded $0.00") {
			t.Errorf("%q produced a nonsense amount", bad)
		}
	}
}
