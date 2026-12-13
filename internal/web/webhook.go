package web

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/guest"
	"github.com/srikrishna180/driving-schools/internal/payment"
)

// maxWebhookBody bounds what will be read from the request.
//
// The signature is computed over the whole body, so it cannot be verified
// until it has all been read — which makes an unbounded read a way to
// exhaust memory from an unauthenticated endpoint.
const maxWebhookBody = 1 << 20 // 1MB

// handleStripeWebhook turns a confirmed payment into a booking.
//
// This is where the slot is actually taken. Doing it here rather than when
// the form is submitted means an abandoned checkout never holds a slot, and
// a booking only exists once the money really arrived.
func (s *Server) handleStripeWebhook(w http.ResponseWriter, r *http.Request) {
	if s.stripe == nil {
		http.NotFound(w, r)
		return
	}

	payload, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody))
	if err != nil {
		http.Error(w, "could not read body", http.StatusBadRequest)
		return
	}

	event, err := s.stripe.VerifyWebhook(payload, r.Header.Get("Stripe-Signature"), s.now())
	if err != nil {
		// Logged at warning, not error: an unsigned request here is someone
		// probing, which is expected background noise on a public endpoint.
		slog.Warn("rejected a stripe webhook", "err", err)
		http.Error(w, "signature verification failed", http.StatusBadRequest)
		return
	}

	if event.Type != "payment_intent.succeeded" {
		// Acknowledged so Stripe stops retrying something we do not act on.
		w.WriteHeader(http.StatusOK)
		return
	}

	intent, err := payment.IntentFrom(event)
	if err != nil {
		slog.Error("webhook event had no usable intent", "event", event.ID, "err", err)
		// 200 anyway: retrying will not make a malformed event parse, and a
		// permanent failure left unacknowledged is retried for days.
		w.WriteHeader(http.StatusOK)
		return
	}

	// A package purchase and a booking arrive through the same webhook and
	// mean completely different things.
	if intent.Metadata["kind"] == "package" {
		if err := s.fulfilPackage(r.Context(), intent); err != nil {
			slog.Error("package fulfilment failed", "intent", intent.ID, "err", err)
			http.Error(w, "could not fulfil", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}

	if err := s.fulfil(r.Context(), intent); err != nil {
		// 500 so Stripe retries. A transient database failure here must not
		// leave somebody paid-for-but-not-booked.
		slog.Error("fulfilment failed", "intent", intent.ID, "err", err)
		http.Error(w, "could not fulfil", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// fulfil creates the booking a payment paid for.
//
// Idempotent, because Stripe retries and may deliver the same event twice.
// The unique index on stripe_payment_intent_id is the real guarantee; this
// check just avoids the noise of relying on a constraint violation.
func (s *Server) fulfil(ctx context.Context, intent payment.Intent) error {
	var existing string
	err := s.db.QueryRow(
		"SELECT id FROM bookings WHERE stripe_payment_intent_id = ?", intent.ID,
	).Scan(&existing)
	if err == nil {
		slog.Info("payment already fulfilled", "intent", intent.ID, "booking", existing)
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	m := intent.Metadata
	tenantID, schoolName, _, err := s.tenant()
	if err != nil {
		return err
	}

	details, err := guest.ParseDetails(m["guestName"], m["guestEmail"], m["guestPhone"], m["address"])
	if err != nil {
		// The details were validated before the payment was opened, so this
		// means the metadata was lost or mangled. Refusing is wrong — the
		// customer has paid — so it is recorded loudly and the booking is
		// made with what is there.
		slog.Error("paid booking has unusable guest details",
			"intent", intent.ID, "err", err)
	}

	// A signed-in customer already has a client row, carried through the
	// metadata. Falling back to the guest lookup would give them a second,
	// account-less row and their booking history would appear to split.
	clientID := m["clientId"]
	if clientID == "" {
		clientID, err = guest.FindOrCreateClient(s.db, tenantID, details)
		if err != nil {
			return err
		}
	}

	// Credit that was applied alongside the card payment. Parsed rather
	// than recomputed: the balance may have moved since checkout, and what
	// was agreed at the time is what should be charged.
	creditUsed, _ := strconv.ParseFloat(m["creditUsed"], 64)

	// What was captured, converted back from cents — not the price the
	// form claimed. Plus any credit applied, so `price` stays what the
	// booking was worth and the ledger shows how it was paid.
	price := float64(intent.Amount)/100 + creditUsed

	made, err := booking.CreateConfirmed(s.db, booking.CreateParams{
		TenantID:              tenantID,
		InstructorID:          m["instructorId"],
		ClientID:              clientID,
		StartTime:             m["startTime"],
		EndTime:               m["endTime"],
		Price:                 price,
		StripePaymentIntentID: intent.ID,
		CreditApplied:         creditUsed,
		ServiceAddress:        details.Address,
		// Carried through Stripe's metadata: the webhook is a fresh
		// request from their servers with no session behind it.
		Transmission: m["transmission"],
	})
	if err != nil {
		if errors.Is(err, booking.ErrSlotUnavailable) {
			// Someone else took the slot between payment and fulfilment.
			// The money is real, so this needs a human — refusing silently
			// would leave a customer charged for nothing.
			slog.Error("PAID BUT UNBOOKABLE — refund needed",
				"intent", intent.ID, "start", m["startTime"],
				"instructor", m["instructorId"], "email", m["guestEmail"])
			return nil // acknowledged; retrying cannot free the slot
		}
		if errors.Is(err, booking.ErrCreditSpent) {
			// The credit this payment was quoted against went on another
			// booking between the intent opening and Stripe calling us.
			// The card portion was still captured, so this needs a human
			// for the same reason as above — and acknowledging matters
			// just as much, because the credit is not coming back and
			// Stripe would otherwise retry this for days.
			slog.Error("PAID BUT CREDIT ALREADY SPENT — needs a human",
				"intent", intent.ID, "credit", creditUsed,
				"start", m["startTime"], "email", m["guestEmail"])
			return nil
		}
		return err
	}

	slog.Info("booking fulfilled", "booking", made.BookingID, "intent", intent.ID)

	// After the write has committed, and never awaited into the failure
	// path: a booking that exists must not be reported as failed because an
	// email bounced.
	go s.mail.Send(context.WithoutCancel(ctx), email.Confirmation(email.Booking{
		ClientName:  details.Name,
		ClientEmail: details.Email,
		SchoolName:  schoolName,
		StartTime:   domain.FormatDateTimeLong(m["startTime"]),
		Price:       price,
		Address:     details.Address,
		ManageURL:   guest.URL(s.appURL, s.secret, made.BookingID),
		// Looked up from the metadata the checkout carried, since the
		// webhook has no session and no view behind it.
		Transmission: s.cfg.TransmissionLabel(m["transmission"]),
	}, "lesson"))

	return nil
}

// fulfilPackage turns a paid bundle into spendable credit.
//
// Idempotent on the payment intent, because Stripe retries and crediting
// somebody twice for one payment is money given away.
func (s *Server) fulfilPackage(ctx context.Context, intent payment.Intent) error {
	m := intent.Metadata

	tenantID, _, _, err := s.tenant()
	if err != nil {
		return err
	}

	clientID := m["clientId"]
	if clientID == "" {
		// Buying requires an account, so this should be impossible. It is
		// recorded rather than guessed at: inventing a client row here
		// would put somebody's credit on a stranger's account.
		slog.Error("paid package has no client", "intent", intent.ID)
		return nil
	}

	creditValue, _ := strconv.ParseFloat(m["creditValue"], 64)
	if creditValue <= 0 {
		// Fall back to what was actually paid rather than crediting
		// nothing — the customer has paid either way.
		creditValue = float64(intent.Amount) / 100
		slog.Error("paid package had no credit value; falling back to the amount paid",
			"intent", intent.ID, "amount", creditValue)
	}

	return booking.CreditPackage(s.db, tenantID, clientID,
		m["packageName"], intent.ID, creditValue, s.now())
}
