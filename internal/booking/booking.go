// Package booking creates, cancels and prices bookings against the database.
//
// The rules that need no database live in internal/domain; what lives here
// is everything that has to be atomic.
package booking

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// ErrSlotUnavailable means somebody else took the slot first.
var ErrSlotUnavailable = errors.New("that slot was just booked — please pick another time")

// ErrCreditSpent is a booking trying to spend credit that is not there.
//
// The balance is read when the page is built and the debit is written
// when the booking commits. Between those two moments the same credit
// can be spent again — two tabs, a double-click, or two payment
// intents opened before either completed. Both bookings used to
// commit, the ledger went negative, and AvailableBalance clamps at
// zero, so nothing anywhere showed that it had happened.
var ErrCreditSpent = errors.New("that credit has already been used — please refresh and try again")

// NewClient creates the customer as part of the same transaction as their
// first booking, so a guest never ends up as a client row with no booking.
type NewClient struct {
	UserID string // empty for a guest: nobody is signed in behind them
	Name   string
	Email  string
	Phone  string
}

// CreateParams describes the booking to make.
type CreateParams struct {
	TenantID     string
	InstructorID string
	StartTime    string // "2026-08-27T09:00", wall clock in the school's zone
	EndTime      string
	Price        float64

	// Either an existing customer...
	ClientID string
	// ...or one to create alongside the booking.
	CreateClient *NewClient

	StripePaymentIntentID string
	// Account credit spent on this booking, recorded as a debit.
	CreditApplied float64
	CreditNote    string
	// Where to attend, when the business travels to the customer.
	ServiceAddress string

	// Which gearbox the lesson is in. Empty where the school does not
	// ask. Stored on the booking rather than derived from the instructor:
	// someone who teaches both would otherwise leave it unanswerable, and
	// "which car did we agree on" has to stay answerable after the fact.
	Transmission string
}

// Result identifies what was written.
type Result struct {
	BookingID string
	ClientID  string
}

// CreateConfirmed is the ONLY place a confirmed booking may be created.
//
// Every caller used to check for a clash and then insert, as two statements.
// Two people buying the same slot could both pass the check before either
// wrote, and both got the lesson. The fix has two halves and needs both:
//
//  1. BEGIN IMMEDIATE takes SQLite's write lock up front, so a second caller
//     waits for the first to commit rather than reading a stale snapshot.
//     store.Tx does this.
//  2. The clash check runs INSIDE that transaction, so it sees everything
//     committed before it and cannot be separated from the insert.
//
// A bare INSERT anywhere else reintroduces the race. SQLite has no range
// exclusion constraint, so the partial unique index on
// (instructor_id, start_time) only catches identical slots — a 09:00 lesson
// overlapping a 09:30 one is caught here or not at all.
func CreateConfirmed(db *store.DB, p CreateParams) (Result, error) {
	if p.ClientID == "" && p.CreateClient == nil {
		return Result{}, errors.New("booking needs an existing client or one to create")
	}

	var out Result
	err := db.Tx(func(tx *sql.Tx) error {
		// Any overlap, not just an identical slot. Times are stored as
		// sortable wall-clock strings, so string comparison is chronological
		// — and the half-open comparison means back-to-back bookings
		// (09:15-09:45 then 09:45-10:15) are not a clash.
		var clash string
		err := tx.QueryRow(`
			SELECT id FROM bookings
			WHERE instructor_id = ?
			  AND status = 'confirmed'
			  AND start_time < ?
			  AND end_time > ?
			LIMIT 1`,
			p.InstructorID, p.EndTime, p.StartTime,
		).Scan(&clash)

		switch {
		case err == nil:
			return ErrSlotUnavailable
		case !errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("clash check: %w", err)
		}

		clientID := p.ClientID
		if clientID == "" {
			clientID = domain.NewID()
			var userID any
			if p.CreateClient.UserID != "" {
				userID = p.CreateClient.UserID
			}
			if _, err := tx.Exec(`
				INSERT INTO clients (id, tenant_id, user_id, name, email, phone)
				VALUES (?, ?, ?, ?, ?, ?)`,
				clientID, p.TenantID, userID,
				p.CreateClient.Name, p.CreateClient.Email, nullIfEmpty(p.CreateClient.Phone),
			); err != nil {
				return fmt.Errorf("create client: %w", err)
			}
		}

		bookingID := domain.NewID()

		// One payment can cover several bookings, but the unique index means
		// only one row may hold the intent id. The payment group links the
		// rest — without it the second slot of a two-slot purchase could
		// never be refunded at all.
		var groupID any
		if p.StripePaymentIntentID != "" {
			groupID = domain.NewID()
		}

		if _, err := tx.Exec(`
			INSERT INTO bookings (
				id, tenant_id, instructor_id, client_id,
				start_time, end_time, price, status,
				stripe_payment_intent_id, payment_group_id, service_address,
				transmission
			) VALUES (?, ?, ?, ?, ?, ?, ?, 'confirmed', ?, ?, ?, ?)`,
			bookingID, p.TenantID, p.InstructorID, clientID,
			p.StartTime, p.EndTime, p.Price,
			nullIfEmpty(p.StripePaymentIntentID), groupID, nullIfEmpty(p.ServiceAddress),
			nullIfEmpty(p.Transmission),
		); err != nil {
			return fmt.Errorf("insert booking: %w", err)
		}

		// Debit the credit only now that the booking it paid for exists.
		// Doing it earlier means a failed insert leaves someone's balance
		// spent on nothing.
		if p.CreditApplied > 0 {
			// Checked here, inside the write lock, for the same reason
			// the clash check is: whatever the caller read is already
			// stale by the time we get here. A caller that validated the
			// balance first is not enough, and neither is trusting the
			// amount it passed — the webhook's figure comes from payment
			// metadata written when the intent was opened, which may be
			// several minutes and another booking ago.
			//
			// Summed raw rather than through AvailableBalance, which
			// clamps negatives to zero: a ledger already overdrawn has to
			// read as overdrawn here or this check waves it through.
			var balance sql.NullFloat64
			if err := tx.QueryRow(`
				SELECT coalesce(sum(amount), 0) FROM account_credits
				WHERE tenant_id = ? AND client_id = ?`,
				p.TenantID, clientID,
			).Scan(&balance); err != nil {
				return fmt.Errorf("reading credit balance: %w", err)
			}
			// A cent of tolerance: both sides are money rounded to two
			// places, and refusing a booking over a floating-point
			// remainder would be its own bug.
			if p.CreditApplied > balance.Float64+0.005 {
				return ErrCreditSpent
			}

			note := p.CreditNote
			if note == "" {
				note = "Credit applied to booking " + bookingID
			}
			// Credits are a ledger, not a balance column: a debit is a
			// negative amount, so a balance is a plain SUM.
			if _, err := tx.Exec(`
				INSERT INTO account_credits (
					id, tenant_id, client_id, amount, type,
					source_booking_id, non_cash, note
				) VALUES (?, ?, ?, ?, 'debit', ?, 1, ?)`,
				domain.NewID(), p.TenantID, clientID, -p.CreditApplied, bookingID, note,
			); err != nil {
				return fmt.Errorf("debit credit: %w", err)
			}
		}

		out = Result{BookingID: bookingID, ClientID: clientID}
		return nil
	})

	return out, err
}

// AvailableBalance is a customer's spendable credit.
//
// Summed from the ledger rather than read from a column, so the two can
// never disagree. Clamped at zero: a negative balance would be a bug, and
// showing one to a customer is worse than showing nothing.
func AvailableBalance(db *store.DB, tenantID, clientID string) (float64, error) {
	var total sql.NullFloat64
	err := db.QueryRow(`
		SELECT coalesce(sum(amount), 0) FROM account_credits
		WHERE tenant_id = ? AND client_id = ?`,
		tenantID, clientID,
	).Scan(&total)
	if err != nil {
		return 0, err
	}
	if !total.Valid || total.Float64 < 0 {
		return 0, nil
	}
	return total.Float64, nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
