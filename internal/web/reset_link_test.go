package web

import (
	"strings"
	"testing"
)

// The reset page used to render its form for any token at all, checking
// only on submit. So somebody clicking a week-old link from their inbox
// was shown "Choose a new password", chose one, and was told afterwards
// that the link was dead — having to start over with the password they
// had just invented.
//
// The security was never the problem: the POST has always verified the
// token. This is about not wasting somebody's time.
func TestADeadResetLinkSaysSoBeforeTheForm(t *testing.T) {
	_, h := testServer(t)

	page := body(t, h, "/reset-password?token=a-link-from-last-week")

	if strings.Contains(page, `name="password"`) {
		t.Error("a dead reset link still offered the password form")
	}
	if !strings.Contains(page, "expired") {
		t.Error("the page does not say the link has expired")
	}
	// Telling somebody they are stuck without telling them the way out
	// is only half an answer.
	if !strings.Contains(page, "/forgot-password") {
		t.Error("no link to request a fresh one")
	}
}

// And the other half: looking at a live link must not spend it, or the
// form could never be submitted.
func TestOpeningALiveResetLinkDoesNotSpendIt(t *testing.T) {
	s, h := testServer(t)

	token, _, err := s.sessions.CreateResetToken("user1@user1.com", s.now())
	if err != nil {
		t.Skipf("minting a token for the seeded user: %v", err)
	}

	for i := 1; i <= 3; i++ {
		page := body(t, h, "/reset-password?token="+token)
		if !strings.Contains(page, `name="password"`) {
			t.Fatalf("view %d: the form was gone, so looking spent the token", i)
		}
	}

	// Still good for its one real use.
	if _, err := s.sessions.SpendResetToken(token, s.now()); err != nil {
		t.Errorf("the token would not spend after being viewed: %v", err)
	}
}
