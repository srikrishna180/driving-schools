package web

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Manual refunds.
//
// Separate from the automatic refund a school cancellation triggers: this is
// the owner deciding to return money for a reason the policy does not cover.
//
// Three rules, each of which exists because getting it wrong costs real
// money:
//
//   - Owner only. An instructor refunding a customer is the business's money
//     leaving on someone else's say-so.
//   - Never more than what remains. A booking refunded twice for its full
//     price has paid the customer twice.
//   - Reverse the credit it replaces. A customer who was credited at
//     cancellation and is now refunded to the card has been compensated
//     twice for one lesson unless the credit is taken back.

type refundable struct {
	ID        string
	TenantID  string
	ClientID  string
	Price     float64
	IntentID  string
	Refunded  float64
	Credited  float64
	Cancelled bool
}

// loadRefundable gathers everything the decision needs in one read.
func (s *Server) loadRefundable(tenantID, bookingID string) (refundable, error) {
	var b refundable
	var intent sql.NullString
	err := s.db.QueryRow(`
		SELECT b.id, b.tenant_id, b.client_id, b.price, b.stripe_payment_intent_id,
		       COALESCE((SELECT sum(refund_amount) FROM refund_audit_log
		                 WHERE booking_id = b.id), 0),
		       COALESCE((SELECT sum(credited_amount) FROM cancellations
		                 WHERE booking_id = b.id), 0),
		       EXISTS(SELECT 1 FROM cancellations WHERE booking_id = b.id)
		FROM bookings b
		WHERE b.id = ? AND b.tenant_id = ?`, bookingID, tenantID,
	).Scan(&b.ID, &b.TenantID, &b.ClientID, &b.Price, &intent,
		&b.Refunded, &b.Credited, &b.Cancelled)
	b.IntentID = intent.String
	return b, err
}

// handleRefund issues a refund. Wrapped in requireOwner at registration, so
// an instructor reaching this URL gets a 404 — they have no business knowing
// the endpoint exists.
func (s *Server) handleRefund(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	bookingID := r.PathValue("id")
	b, err := s.loadRefundable(st.TenantID, bookingID)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, r, http.StatusNotFound, "That booking doesn't exist.")
		return
	}
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load that booking.")
		return
	}

	if b.IntentID == "" {
		fail(w, r, http.StatusBadRequest,
			"This booking has no card payment to refund — it was paid with credit or taken by hand.")
		return
	}

	remaining := round2(b.Price - b.Refunded)
	if remaining <= 0 {
		fail(w, r, http.StatusBadRequest,
			"This booking has already been refunded in full ("+money(b.Refunded)+").")
		return
	}

	// An empty amount means the rest of it, which is the common case.
	amount := remaining
	if raw := strings.TrimSpace(r.FormValue("amount")); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v <= 0 {
			fail(w, r, http.StatusBadRequest, "Enter a refund amount greater than zero.")
			return
		}
		amount = round2(v)
	}
	if amount > remaining {
		fail(w, r, http.StatusBadRequest,
			"That's more than the "+money(remaining)+" still refundable on this booking.")
		return
	}

	if s.stripe == nil {
		fail(w, r, http.StatusServiceUnavailable,
			"Refunds need Stripe configured on this deployment.")
		return
	}

	// Whether to reverse the credit is decided inside recordRefund's
	// transaction, not here: this read happened before the Stripe call
	// and two refunds submitted together would both see no prior one
	// and both claw the credit back.

	if _, err := s.stripe.CreateRefund(r.Context(), b.IntentID, amount); err != nil {
		// Stripe refused, so nothing is written here. The alternative —
		// recording a refund that did not happen — would have the books
		// disagree with the bank.
		fail(w, r, http.StatusBadGateway,
			"Stripe refused the refund. Check the Stripe dashboard before trying again.")
		return
	}

	reason := strings.TrimSpace(r.FormValue("reason"))
	_, err = recordRefund(s.db, b, st.ID, amount, reason)
	if err != nil {
		// The money has already left. Say so plainly rather than implying
		// the refund failed — the owner needs to know the card was credited
		// even though the record did not save.
		fail(w, r, http.StatusInternalServerError,
			"The card was refunded "+money(amount)+" but recording it failed. "+
				"Do not refund again; check the Stripe dashboard.")
		return
	}

	// After the commit, and never fatal: losing the audit line is bad,
	// losing the refund would be worse.
	booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
		"booking.refund", money(amount)+" refunded to card"+reasonSuffix(reason),
		"booking", b.ID, s.now())

	// The amount travels, because the list it lands on looks identical
	// either way: the row keeps its price and only the button vanishes.
	// Sending the owner back with no word at all after money has left
	// the business is the one place in the app where silence is not an
	// option — and ?refunded=1 was read by nothing, so that is exactly
	// what happened.
	back := "/bookings?refunded=" + strconv.FormatFloat(amount, 'f', 2, 64)
	// Their search survives the round trip; losing it meant hunting for
	// the row again to check the refund had landed.
	if q := strings.TrimSpace(r.FormValue("q")); q != "" {
		back += "&q=" + url.QueryEscape(q)
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func reasonSuffix(reason string) string {
	if reason == "" {
		return ""
	}
	return " — " + reason
}

// recordRefund writes the books after the money has moved.
//
// Separated from the handler so the SQL is exercised by a test: this runs
// only after Stripe has already succeeded, so a mistake here — a wrong
// column name, say — surfaces as money gone with no record of it, which is
// the one failure the handler cannot undo.
//
// The reversal is a debit carrying the same shape every other credit row
// has: negative amount, type 'debit', non_cash, pointed at the booking it
// came from, so the balance stays a plain SUM.
func recordRefund(db *store.DB, b refundable, adminUserID string,
	amount float64, reason string) (string, error) {

	var reversedID string
	err := db.Tx(func(tx *sql.Tx) error {
		// Whether this is the first refund is read here, under the write
		// lock, rather than carried in from before the Stripe call. Two
		// partial refunds submitted together would otherwise both have
		// seen none and both reversed the credit, taking it off the
		// customer twice for one lesson.
		var priorRefunds int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM refund_audit_log
		                       WHERE booking_id = ?`, b.ID).Scan(&priorRefunds); err != nil {
			return err
		}

		reverse := 0.0
		if b.Credited > 0 && priorRefunds == 0 {
			reverse = b.Credited
		}

		if reverse > 0 {
			reversedID = domain.NewID()
			if _, err := tx.Exec(`
				INSERT INTO account_credits (
					id, tenant_id, client_id, amount, type,
					source_booking_id, non_cash, note
				) VALUES (?, ?, ?, ?, 'debit', ?, 1, ?)`,
				reversedID, b.TenantID, b.ClientID, -reverse, b.ID,
				"Reversed: refunded to card"); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`
			INSERT INTO refund_audit_log (id, tenant_id, booking_id, admin_user_id,
			                              refund_amount, reason, reversed_credit_id)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			domain.NewID(), b.TenantID, b.ID, adminUserID, amount,
			nullIfEmpty(reason), nullIfEmpty(reversedID))
		return err
	})
	return reversedID, err
}
