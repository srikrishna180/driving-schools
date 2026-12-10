package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheLedgerExplainsTheBalance(t *testing.T) {
	// Credits are a ledger, not a balance column: the running total down
	// the page is what makes "why is my balance $140" answerable.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")
	clientID := clientOf(t, s, "user2@user2.com")

	var tenantID string
	s.db.QueryRow("SELECT tenant_id FROM clients WHERE id = ?", clientID).Scan(&tenantID)
	for i, row := range []struct {
		amount float64
		kind   string
		note   string
	}{
		{100, "credit", "Package purchase"},
		{-30, "debit", "Used on a lesson"},
	} {
		s.db.Exec(`INSERT INTO account_credits (id, tenant_id, client_id, amount, type, non_cash, note)
		           VALUES (?, ?, ?, ?, ?, 1, ?)`,
			"ledger-test-"+string(rune('a'+i)), tenantID, clientID, row.amount, row.kind, row.note)
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM account_credits WHERE id LIKE 'ledger-test-%'") })

	r := httptest.NewRequest("GET", "/my-credit", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{"Package purchase", "Used on a lesson"} {
		if !strings.Contains(body, want) {
			t.Errorf("the ledger omits %q", want)
		}
	}

	// The balance shown must equal the plain SUM of the rows.
	var sum float64
	s.db.QueryRow("SELECT COALESCE(sum(amount),0) FROM account_credits WHERE client_id = ?",
		clientID).Scan(&sum)
	if !strings.Contains(body, money(sum)) {
		t.Errorf("the page does not show the balance %s", money(sum))
	}
}

func TestAReceiptIsScopedToItsOwner(t *testing.T) {
	// A receipt names a person, a price and a pick-up address.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")
	id, _ := seedBooking(t, s, "user2@user2.com", -3)

	// Reassign it to somebody else.
	var other string
	if err := s.db.QueryRow(`SELECT id FROM clients WHERE id != (
	                           SELECT client_id FROM bookings WHERE id = ?) LIMIT 1`, id).
		Scan(&other); err != nil {
		t.Skip("only one client")
	}
	s.db.Exec("UPDATE bookings SET client_id = ? WHERE id = ?", other, id)

	r := httptest.NewRequest("GET", "/my-bookings/"+id+"/receipt", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404 for somebody else's receipt", w.Code)
	}
}

func TestAReceiptSplitsCardAndCredit(t *testing.T) {
	// Derived from the ledger rather than stored, so the receipt cannot
	// disagree with the balance the customer sees.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")
	id, clientID := seedBooking(t, s, "user2@user2.com", -4)

	var tenantID string
	s.db.QueryRow("SELECT tenant_id FROM bookings WHERE id = ?", id).Scan(&tenantID)
	// $70 lesson, $30 of it paid with credit.
	s.db.Exec(`INSERT INTO account_credits (id, tenant_id, client_id, amount, type,
	                                        source_booking_id, non_cash, note)
	           VALUES ('rcpt-test', ?, ?, -30, 'debit', ?, 1, 'Credit applied')`,
		tenantID, clientID, id)
	t.Cleanup(func() { s.db.Exec("DELETE FROM account_credits WHERE id = 'rcpt-test'") })

	r := httptest.NewRequest("GET", "/my-bookings/"+id+"/receipt", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	body := w.Body.String()
	if !strings.Contains(body, "$30.00") {
		t.Error("the receipt does not show the credit applied")
	}
	if !strings.Contains(body, "$40.00") {
		t.Error("the receipt does not show the remainder paid by card")
	}
	// It is made to print, so it carries none of the app chrome.
	if strings.Contains(body, "staff-nav") || strings.Contains(body, "account-nav") {
		t.Error("the receipt carries navigation onto a printed page")
	}
}

func TestJoiningTheWaitlistTwiceIsOneEntry(t *testing.T) {
	// Idempotent on (instructor, client, date): a duplicate would mean two
	// emails for one cancellation.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")
	clientID := clientOf(t, s, "user2@user2.com")

	var instructorID string
	s.db.QueryRow(`SELECT id FROM instructors WHERE deactivated_at IS NULL LIMIT 1`).Scan(&instructorID)
	t.Cleanup(func() { s.db.Exec("DELETE FROM waitlist_entries WHERE client_id = ?", clientID) })

	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("POST", "/waitlist",
			strings.NewReader("instructor="+instructorID+"&date=2027-03-01"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("join %d got %d: %s", i+1, w.Code, w.Body.String())
		}
	}

	var n int
	s.db.QueryRow(`SELECT count(*) FROM waitlist_entries
	               WHERE client_id = ? AND date = '2027-03-01'`, clientID).Scan(&n)
	if n != 1 {
		t.Errorf("%d waitlist entries, want 1", n)
	}
}

func TestTheSuccessPageDoesNotClaimAnUnwrittenBooking(t *testing.T) {
	// Stripe's redirect can beat its own webhook. Saying "confirmed" for a
	// booking the database has not been told about would be claiming
	// something untrue at the exact moment the customer is anxious.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")

	r := httptest.NewRequest("GET", "/booking/success?booking=does-not-exist", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "being written") {
		t.Error("the page does not explain that the booking is still landing")
	}
	if strings.Contains(body, "is confirmed") {
		t.Error("the page confirmed a booking it could not see")
	}
}

func TestStripeReturnsToARouteThatExists(t *testing.T) {
	// The return_url shipped pointing at /booking/thanks, which was never
	// a route: a guest who paid landed on a bare "404 page not found" with
	// no idea whether their money had gone.
	s, h := testServer(t)

	// Whatever the checkout names, the app must answer it.
	r := httptest.NewRequest("GET", "/book/confirm?instructor=x&minutes=60&start=2030-01-01T09:00", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	for _, path := range extractReturnURLs(w.Body.String()) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code == http.StatusNotFound {
			t.Errorf("Stripe would return the customer to %s, which 404s", path)
		}
	}
	_ = s
}

func extractReturnURLs(body string) []string {
	var out []string
	for _, part := range strings.Split(body, "window.location.origin + '") {
		if i := strings.Index(part, "'"); i > 0 && strings.HasPrefix(part, "/") {
			out = append(out, part[:i])
		}
	}
	return out
}

func TestAGuestIsNotSentToLoginAfterPaying(t *testing.T) {
	// Most bookings here are guests, who have no account. Gating the
	// landing page behind a session sent them to a login form seconds
	// after their card was charged.
	_, h := testServer(t)

	r := httptest.NewRequest("GET", "/booking/success?payment_intent=pi_nonexistent&redirect_status=succeeded", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code == http.StatusSeeOther || w.Code == http.StatusFound {
		t.Fatalf("a guest was redirected to %q after paying", w.Header().Get("Location"))
	}
	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Payment received") {
		t.Error("the page does not confirm the payment")
	}
}

func TestTheSuccessPageFindsABookingByItsPaymentIntent(t *testing.T) {
	// That id is known only to whoever completed the payment, and it is
	// the same identifier the webhook fulfils against — so the page and
	// the fulfilment cannot describe different bookings.
	s, h := testServer(t)
	id, _ := seedBooking(t, s, "user2@user2.com", 26)
	s.db.Exec("UPDATE bookings SET stripe_payment_intent_id = 'pi_success_test' WHERE id = ?", id)

	r := httptest.NewRequest("GET", "/booking/success?payment_intent=pi_success_test&redirect_status=succeeded", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	body := w.Body.String()
	if !strings.Contains(body, "is confirmed") {
		t.Errorf("the booking was not resolved from its intent: %s", body[:min(400, len(body))])
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
