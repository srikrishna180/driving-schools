package web

import (
	"context"
	"strconv"
	"sync"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/payment"
)

// fulfil is the only place a paid booking comes into existence, and it
// runs from a Stripe webhook with no session behind it. Stripe retries
// — on its own schedule, and sometimes in parallel — so every one of
// these deliveries has to land on the same single booking.
//
// Nothing exercised it directly before this. The live checks during
// development went through the real Stripe CLI, which proves the happy
// path on one machine and nothing about the awkward ones.

func intentFor(t *testing.T, s *Server, id, start, end string,
	amountCents int64, credit float64) payment.Intent {
	t.Helper()
	var tenantID, instructorID string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)
	s.db.QueryRow(`SELECT id FROM instructors WHERE deactivated_at IS NULL
	               AND takes_bookings = 1 LIMIT 1`).Scan(&instructorID)

	return payment.Intent{
		ID: id, Status: "succeeded", Amount: amountCents, Currency: "aud",
		Metadata: map[string]string{
			"instructorId": instructorID,
			"startTime":    start,
			"endTime":      end,
			"minutes":      "60",
			"guestName":    "Webhook Guest",
			"guestEmail":   "webhook@example.invalid",
			"guestPhone":   "0400000000",
			"creditUsed":   strconv.FormatFloat(credit, 'f', 2, 64),
		},
	}
}

func bookingsFor(t *testing.T, s *Server, intentID string) int {
	t.Helper()
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM bookings
	               WHERE stripe_payment_intent_id = ?`, intentID).Scan(&n)
	return n
}

// Stripe delivers the same event more than once as a matter of course.
func TestReplayingAPaymentCreatesOneBooking(t *testing.T) {
	s, _ := testServer(t)
	id := "pi_replay_" + domain.NewID()
	in := intentFor(t, s, id, "2098-07-01T09:00", "2098-07-01T10:00", 7000, 0)

	for i := 0; i < 3; i++ {
		if err := s.fulfil(context.Background(), in); err != nil {
			t.Fatalf("delivery %d: %v", i+1, err)
		}
	}
	if n := bookingsFor(t, s, id); n != 1 {
		t.Errorf("%d bookings from three deliveries of one payment, want 1", n)
	}
}

// Two deliveries arriving together. The guard is a read followed by an
// insert, so the unique index is what has to hold here — and a
// duplicate must not be reported as success, or a real failure would
// look the same.
func TestSimultaneousDeliveriesCreateOneBooking(t *testing.T) {
	s, _ := testServer(t)
	id := "pi_race_" + domain.NewID()
	in := intentFor(t, s, id, "2098-07-02T09:00", "2098-07-02T10:00", 7000, 0)

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			s.fulfil(context.Background(), in)
		}()
	}
	close(start)
	wg.Wait()

	if n := bookingsFor(t, s, id); n != 1 {
		t.Errorf("%d bookings from four simultaneous deliveries, want 1", n)
	}
}

// The price is the money Stripe actually captured plus the credit
// applied — never a figure the customer's browser sent. This is the
// rule the whole payment design rests on.
func TestThePriceComesFromWhatWasCaptured(t *testing.T) {
	s, _ := testServer(t)

	// A registered customer holding the credit the payment expects to
	// spend. Without this the booking is rightly refused and the test
	// would pass having asserted nothing.
	tenantID, clientID := registeredClientWithCredit(t, s, 40)

	id := "pi_price_" + domain.NewID()
	// $30 on the card, $40 of credit: a $70 lesson.
	in := intentFor(t, s, id, "2098-07-03T09:00", "2098-07-03T10:00", 3000, 40)
	in.Metadata["clientId"] = clientID
	delete(in.Metadata, "guestEmail")
	_ = tenantID

	if err := s.fulfil(context.Background(), in); err != nil {
		t.Fatalf("fulfil: %v", err)
	}

	var price float64
	if err := s.db.QueryRow(`SELECT price FROM bookings
	                         WHERE stripe_payment_intent_id = ?`, id).Scan(&price); err != nil {
		t.Fatalf("no booking was written: %v", err)
	}
	if price != 70 {
		t.Errorf("price = %v, want 70 ($30 captured + $40 credit)", price)
	}
}

// registeredClientWithCredit returns a client who can actually spend
// credit, so a test that means to exercise the credit path does not
// quietly take the refusal branch instead.
func registeredClientWithCredit(t *testing.T, s *Server, amount float64) (string, string) {
	t.Helper()
	var tenantID, clientID string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)
	if err := s.db.QueryRow(`SELECT id FROM clients
	                         WHERE user_id IS NOT NULL LIMIT 1`).Scan(&clientID); err != nil {
		t.Skipf("no registered client in the fixture: %v", err)
	}
	if _, err := s.db.Exec(`
		INSERT INTO account_credits (id, tenant_id, client_id, amount, type, note)
		VALUES (?, ?, ?, ?, 'credit', 'test float')`,
		domain.NewID(), tenantID, clientID, amount); err != nil {
		t.Fatalf("seeding credit: %v", err)
	}
	return tenantID, clientID
}

// A replayed delivery must not debit the credit a second time.
func TestReplayDoesNotDebitCreditTwice(t *testing.T) {
	s, _ := testServer(t)

	var tenantID, clientID string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)
	s.db.QueryRow(`SELECT c.id FROM clients c WHERE c.user_id IS NOT NULL LIMIT 1`).
		Scan(&clientID)
	if clientID == "" {
		t.Skip("no registered client in the fixture")
	}
	if _, err := s.db.Exec(`
		INSERT INTO account_credits (id, tenant_id, client_id, amount, type, note)
		VALUES (?, ?, ?, 40, 'credit', 'replay test')`,
		domain.NewID(), tenantID, clientID); err != nil {
		t.Fatalf("seed credit: %v", err)
	}
	var before float64
	s.db.QueryRow(`SELECT coalesce(sum(amount),0) FROM account_credits
	               WHERE client_id = ?`, clientID).Scan(&before)

	id := "pi_creditreplay_" + domain.NewID()
	in := intentFor(t, s, id, "2098-07-04T09:00", "2098-07-04T10:00", 3000, 40)
	in.Metadata["clientId"] = clientID
	delete(in.Metadata, "guestEmail")

	for i := 0; i < 3; i++ {
		s.fulfil(context.Background(), in)
	}

	var after float64
	s.db.QueryRow(`SELECT coalesce(sum(amount),0) FROM account_credits
	               WHERE client_id = ?`, clientID).Scan(&after)

	// The booking has to exist, or "the credit was not debited twice"
	// is true only because nothing happened at all.
	if n := bookingsFor(t, s, id); n != 1 {
		t.Fatalf("%d bookings from one payment, want 1", n)
	}
	spent := before - after
	if spent > 40.005 {
		t.Errorf("three deliveries spent %v of credit, want at most 40", spent)
	}
	if spent < 39.995 {
		t.Errorf("the booking was made but only %v of credit was debited, want 40",
			spent)
	}
}

// A payment whose metadata is missing the things a booking needs must
// not produce a half-made booking.
func TestAPaymentWithNothingUsableMakesNoBooking(t *testing.T) {
	s, _ := testServer(t)
	id := "pi_empty_" + domain.NewID()

	in := payment.Intent{ID: id, Status: "succeeded", Amount: 7000,
		Currency: "aud", Metadata: map[string]string{}}
	s.fulfil(context.Background(), in)

	if n := bookingsFor(t, s, id); n != 0 {
		t.Errorf("%d bookings from a payment with no metadata", n)
	}
}
