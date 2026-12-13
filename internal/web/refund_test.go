package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Refunds move real money, so these are about the three ways to lose some.

func TestOnlyTheOwnerCanRefund(t *testing.T) {
	// An instructor refunding a customer is the business's money leaving on
	// someone else's say-so. 404 rather than 403: they have no business
	// knowing the endpoint is there.
	s, h := testServer(t)

	var email string
	err := s.db.QueryRow(`SELECT u.email FROM user u
	                      JOIN instructors i ON i.user_id = u.id
	                      WHERE i.role != 'owner' AND i.deactivated_at IS NULL
	                      LIMIT 1`).Scan(&email)
	if err != nil {
		t.Skip("no non-owner instructor in the database")
	}
	cookie := signIn(t, s, email)
	id, _ := seedBooking(t, s, "user2@user2.com", 12)

	r := httptest.NewRequest("POST", "/bookings/"+id+"/refund", strings.NewReader("amount=10"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("an instructor got %d from the refund endpoint, want 404", w.Code)
	}
}

func TestABookingWithNoCardPaymentCannotBeRefunded(t *testing.T) {
	// Paid with credit, or taken by hand. There is no charge to reverse,
	// and "refunding" it would hand out money that never arrived.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, _ := seedBooking(t, s, "user2@user2.com", 13) // seeded without an intent

	r := httptest.NewRequest("POST", "/bookings/"+id+"/refund", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", w.Code)
	}
	if !strings.Contains(w.Body.String(), "no card payment") {
		t.Errorf("the refusal did not explain itself: %s", w.Body.String())
	}
	var logged int
	s.db.QueryRow("SELECT count(*) FROM refund_audit_log WHERE booking_id = ?", id).Scan(&logged)
	if logged != 0 {
		t.Error("a refund was recorded for a booking with no payment")
	}
}

func TestARefundNeverExceedsWhatIsLeft(t *testing.T) {
	// A booking refunded twice for its full price has paid the customer
	// twice. The guard is the remaining balance, not the original price.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, _ := seedBooking(t, s, "user2@user2.com", 14)

	// Give it a card payment and a refund that already took most of it.
	s.db.Exec("UPDATE bookings SET stripe_payment_intent_id = 'pi_test' WHERE id = ?", id)
	var tenantID string
	s.db.QueryRow("SELECT tenant_id FROM bookings WHERE id = ?", id).Scan(&tenantID)
	s.db.Exec(`INSERT INTO refund_audit_log (id, tenant_id, booking_id, admin_user_id, refund_amount)
	           VALUES ('rf-test', ?, ?, 'someone', 60)`, tenantID, id)
	t.Cleanup(func() { s.db.Exec("DELETE FROM refund_audit_log WHERE id = 'rf-test'") })

	// $70 booking, $60 already back: only $10 remains.
	r := httptest.NewRequest("POST", "/bookings/"+id+"/refund", strings.NewReader("amount=50"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400 — $50 is more than the $10 left", w.Code)
	}
	if !strings.Contains(w.Body.String(), "10.00") {
		t.Errorf("the refusal did not state what remains: %s", w.Body.String())
	}
}

func TestRefundingIsRefusedWhenNothingRemains(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, _ := seedBooking(t, s, "user2@user2.com", 15)

	s.db.Exec("UPDATE bookings SET stripe_payment_intent_id = 'pi_test' WHERE id = ?", id)
	var tenantID string
	s.db.QueryRow("SELECT tenant_id FROM bookings WHERE id = ?", id).Scan(&tenantID)
	s.db.Exec(`INSERT INTO refund_audit_log (id, tenant_id, booking_id, admin_user_id, refund_amount)
	           VALUES ('rf-full', ?, ?, 'someone', 70)`, tenantID, id)
	t.Cleanup(func() { s.db.Exec("DELETE FROM refund_audit_log WHERE id = 'rf-full'") })

	r := httptest.NewRequest("POST", "/bookings/"+id+"/refund", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if !strings.Contains(w.Body.String(), "already been refunded") {
		t.Errorf("a fully refunded booking was offered again: %s", w.Body.String())
	}
}

func TestTheRefundButtonIsNotOfferedWithoutCardMoney(t *testing.T) {
	// The server refuses it anyway, but offering a control that always
	// fails is its own defect.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	seedBooking(t, s, "user2@user2.com", 16) // no payment intent

	r := httptest.NewRequest("GET", "/bookings", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if strings.Contains(w.Body.String(), "/refund") {
		t.Error("a refund form was rendered for a booking with no card payment")
	}
}

func TestTheRefundRecordMatchesTheRealSchema(t *testing.T) {
	// This runs only after Stripe has already moved the money, so a wrong
	// column name here is money gone with no record of it — the one
	// failure the handler cannot undo. The other refund tests all stop
	// before the Stripe call, so none of them touch this SQL.
	s, _ := testServer(t)
	id, clientID := seedBooking(t, s, "user2@user2.com", 17)

	var tenantID string
	s.db.QueryRow("SELECT tenant_id FROM bookings WHERE id = ?", id).Scan(&tenantID)

	// Credited, because this booking was paid with credit that the
	// refund has to reverse: that reversal is the row whose columns
	// this test exists to check against the real schema.
	b := refundable{ID: id, TenantID: tenantID, ClientID: clientID,
		Price: 70, Credited: 70}
	t.Cleanup(func() {
		s.db.Exec("DELETE FROM refund_audit_log WHERE booking_id = ?", id)
		s.db.Exec("DELETE FROM account_credits WHERE source_booking_id = ?", id)
	})

	reversedID, err := recordRefund(s.db, b, "admin-user", 70, "customer complaint")
	if err != nil {
		t.Fatalf("recording a refund failed: %v", err)
	}
	if reversedID == "" {
		t.Fatal("no credit reversal was written")
	}

	// The audit line is there, with its reason and the credit it reversed.
	var amount float64
	var reason, reversed string
	if err := s.db.QueryRow(`SELECT refund_amount, COALESCE(reason,''),
	                                COALESCE(reversed_credit_id,'')
	                         FROM refund_audit_log WHERE booking_id = ?`, id).
		Scan(&amount, &reason, &reversed); err != nil {
		t.Fatalf("no audit row: %v", err)
	}
	if amount != 70 || reason != "customer complaint" || reversed != reversedID {
		t.Errorf("audit row = %v / %q / %q", amount, reason, reversed)
	}

	// The reversal is a negative debit, so the balance stays a plain SUM
	// and the customer is not compensated twice for one lesson.
	var credit float64
	var kind string
	if err := s.db.QueryRow(`SELECT amount, type FROM account_credits WHERE id = ?`,
		reversedID).Scan(&credit, &kind); err != nil {
		t.Fatalf("no reversal row: %v", err)
	}
	if credit != -70 {
		t.Errorf("reversal amount = %v, want -70", credit)
	}
	if kind != "debit" {
		t.Errorf("reversal type = %q, want debit", kind)
	}
}

func TestASecondRefundDoesNotClawTheCreditBackTwice(t *testing.T) {
	// The reversal happens on the first refund only. Reversing again on a
	// second partial refund would take the customer's credit twice for one
	// cancellation.
	s, _ := testServer(t)
	id, clientID := seedBooking(t, s, "user2@user2.com", 18)
	var tenantID string
	s.db.QueryRow("SELECT tenant_id FROM bookings WHERE id = ?", id).Scan(&tenantID)
	t.Cleanup(func() {
		s.db.Exec("DELETE FROM refund_audit_log WHERE booking_id = ?", id)
		s.db.Exec("DELETE FROM account_credits WHERE source_booking_id = ?", id)
	})

	b := refundable{ID: id, TenantID: tenantID, ClientID: clientID,
		Price: 70, Credited: 70}
	// Both calls are told the booking carried credit, as two refunds
	// submitted together both would be: deciding not to reverse twice
	// is the function's job, under the write lock, and not the
	// caller's. It used to be the caller's, and a caller that read
	// before the Stripe call could not see a refund racing it.
	recordRefund(s.db, b, "admin", 40, "")
	recordRefund(s.db, b, "admin", 30, "")

	var reversals int
	s.db.QueryRow(`SELECT count(*) FROM account_credits
	               WHERE source_booking_id = ? AND amount < 0`, id).Scan(&reversals)
	if reversals != 1 {
		t.Errorf("%d credit reversals for one booking, want 1", reversals)
	}
}

// Two partial refunds submitted at the same moment. Each used to read
// the booking before Stripe was called, see no earlier refund, and
// reverse the credit — taking it off the customer twice for one
// lesson. The decision now happens under the write lock.
func TestSimultaneousRefundsReverseTheCreditOnlyOnce(t *testing.T) {
	s, _ := testServer(t)
	id, clientID := seedBooking(t, s, "user2@user2.com", 21)

	var tenantID string
	s.db.QueryRow("SELECT tenant_id FROM bookings WHERE id = ?", id).Scan(&tenantID)
	t.Cleanup(func() {
		s.db.Exec("DELETE FROM refund_audit_log WHERE booking_id = ?", id)
		s.db.Exec("DELETE FROM account_credits WHERE source_booking_id = ?", id)
	})

	b := refundable{ID: id, TenantID: tenantID, ClientID: clientID,
		Price: 70, Credited: 70}

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			recordRefund(s.db, b, "admin", 10, "")
		}()
	}
	close(start)
	wg.Wait()

	var reversals int
	var reversed float64
	s.db.QueryRow(`SELECT count(*), coalesce(sum(amount), 0) FROM account_credits
	               WHERE source_booking_id = ? AND amount < 0`, id).
		Scan(&reversals, &reversed)

	if reversals != 1 {
		t.Errorf("%d credit reversals from four simultaneous refunds, want 1 "+
			"(the customer lost %v of credit for one lesson)", reversals, -reversed)
	}

	// Every refund must still be recorded: not reversing twice is not a
	// licence to lose one.
	var logged int
	s.db.QueryRow(`SELECT count(*) FROM refund_audit_log WHERE booking_id = ?`, id).
		Scan(&logged)
	if logged != 4 {
		t.Errorf("%d refunds recorded of 4; the audit log must hold every one", logged)
	}
}
