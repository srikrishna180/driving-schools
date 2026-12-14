package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

// The confirmation email's only action has to work for the person who
// received it. A signed-in customer sent the signed guest link gets a
// 404 on their own booking, because that link resolves only bookings
// with nobody behind them — which is right, and is exactly why they
// must not be sent it.
func TestAnAccountHolderIsSentTheirOwnBookingsPage(t *testing.T) {
	s, _ := testServer(t)

	var clientID string
	if err := s.db.QueryRow(`SELECT id FROM clients WHERE user_id IS NOT NULL
	                         LIMIT 1`).Scan(&clientID); err != nil {
		t.Skipf("no registered client: %v", err)
	}

	got := s.manageURLFor(clientID, "bk_whatever")
	if strings.Contains(got, "token=") {
		t.Errorf("an account holder was sent a signed guest link, which 404s "+
			"on their own booking: %s", got)
	}
	if !strings.Contains(got, "/my-bookings") {
		t.Errorf("got %q, want their bookings page", got)
	}
}

// A guest has no account to sign in to, so the signed link is the only
// way back to their booking. It must still be sent.
func TestAGuestIsSentTheSignedLink(t *testing.T) {
	s, _ := testServer(t)

	var clientID string
	if err := s.db.QueryRow(`SELECT id FROM clients WHERE user_id IS NULL
	                         LIMIT 1`).Scan(&clientID); err != nil {
		t.Skipf("no guest client: %v", err)
	}

	got := s.manageURLFor(clientID, "bk_whatever")
	if !strings.Contains(got, "token=") {
		t.Errorf("a guest was sent %q — with no account to sign in to, "+
			"they can never reach their booking", got)
	}
	if !strings.Contains(got, "bk_whatever") {
		t.Errorf("the link does not name the booking: %s", got)
	}
}

// An unknown client fails closed: the guest link is refused for an
// account booking, where the reverse mistake would email a working
// link based on a guess.
func TestAnUnknownClientGetsTheLinkThatFailsClosed(t *testing.T) {
	s, _ := testServer(t)
	got := s.manageURLFor("no-such-client", "bk_whatever")
	if !strings.Contains(got, "token=") {
		t.Errorf("got %q, want the signed link", got)
	}
}

// End to end: a signed-in customer's payment produces a confirmation
// whose link actually resolves. This is the case that reached a real
// customer.
func TestTheConfirmationLinkWorksForTheCustomerWhoGotIt(t *testing.T) {
	s, h := testServer(t)

	var clientID string
	if err := s.db.QueryRow(`SELECT id FROM clients WHERE user_id IS NOT NULL
	                         LIMIT 1`).Scan(&clientID); err != nil {
		t.Skipf("no registered client: %v", err)
	}

	id := "pi_manage_" + domain.NewID()
	in := intentFor(t, s, id, "2098-09-01T09:00", "2098-09-01T10:00", 7000, 0)
	in.Metadata["clientId"] = clientID
	delete(in.Metadata, "guestEmail")

	if err := s.fulfil(context.Background(), in); err != nil {
		t.Fatalf("fulfil: %v", err)
	}

	var bookingID string
	if err := s.db.QueryRow(`SELECT id FROM bookings
	                         WHERE stripe_payment_intent_id = ?`, id).Scan(&bookingID); err != nil {
		t.Fatalf("no booking: %v", err)
	}

	link := s.manageURLFor(clientID, bookingID)
	if strings.Contains(link, "token=") {
		// Prove the 404 rather than asserting it from the code: this is
		// what the customer actually experienced.
		path := strings.TrimPrefix(link, s.appURL)
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		t.Fatalf("the emailed link is a guest link and returns %d for the "+
			"customer who received it", w.Code)
	}
}
