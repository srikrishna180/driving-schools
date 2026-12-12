package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// .card is a border and a background; the padding lives in .card-body.
// This form was written as "card stack", which put every field flush
// against the card's edge and hung Save details out of the corner.
func TestYourDetailsSitsInsideItsCard(t *testing.T) {
	s, h := testServer(t)
	r := httptest.NewRequest("GET", "/my-account", nil)
	r.AddCookie(signIn(t, s, "user1@user1.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if strings.Contains(body, `class="card stack"`) {
		t.Error("the form is a bare card again, so its contents touch the edge")
	}
	if !strings.Contains(body, "card-body") || !strings.Contains(body, "card-foot") {
		t.Error("the form has no padded body or footer")
	}
}
