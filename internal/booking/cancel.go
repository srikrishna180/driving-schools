package booking

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Cancelling a booking.
//
// Who called it off decides where the money goes. A customer cancelling gets
// account credit — they accepted that policy when they booked. A *school*
// cancellation gives everything back, because the customer did nothing wrong
// and a supplier that fails to supply cannot force a credit note.

// CancelError is a refusal the caller should show, not a crash.
type CancelError struct{ msg string }

func (e *CancelError) Error() string { return e.msg }

func cancelErr(format string, a ...any) error {
	return &CancelError{msg: fmt.Sprintf(format, a...)}
}

// Sentinel refusals worth matching on.
var (
	ErrBookingNotFound  = &CancelError{msg: "Booking not found."}
	ErrNotConfirmed     = &CancelError{msg: "Only confirmed bookings can be cancelled."}
	ErrAlreadyCancelled = &CancelError{msg: "This booking has already been cancelled."}
)

// Actor is who cancelled, which is what decides the money.
type Actor string

const (
	ByClient     Actor = "client"
	ByInstructor Actor = "instructor"
	ByAdmin      Actor = "admin"
)

// Outcome is what a cancellation did, for the caller to report and email.
type Outcome struct {
	BookingID  string
	FeeAmount  float64
	Credited   float64
	NewBalance float64
	Reason     string
	// True when the school called it off, which is what makes the payment
	// refundable to the card rather than held as credit.
	BySchool bool
}

// Booking is the subset of a booking row this package needs.
type Booking struct {
	ID           string
	TenantID     string
	ClientID     string
	InstructorID string
	StartTime    string
	EndTime      string
	Price        float64
	Status       string
}

// loadCancellable fetches a booking and refuses anything already finalised.
func loadCancellable(db *store.DB, bookingID string) (Booking, error) {
	var b Booking
	err := db.QueryRow(`
		SELECT id, tenant_id, client_id, instructor_id, start_time, end_time, price, status
		FROM bookings WHERE id = ?`, bookingID,
	).Scan(&b.ID, &b.TenantID, &b.ClientID, &b.InstructorID,
		&b.StartTime, &b.EndTime, &b.Price, &b.Status)

	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrBookingNotFound
	}
	if err != nil {
		return b, err
	}
	if b.Status != "confirmed" {
		return b, ErrNotConfirmed
	}
	return b, nil
}

// LoadPolicy reads a school's cancellation terms.
// LoadPolicy reads a school's terms.
//
// The sliding scale comes from the caller rather than the row: it is the
// same text as the published terms of service, so it belongs with the
// deployment's configuration, not in a table an afternoon's clicking can
// change out from under the website. Everything else — the no-show fee, the
// refund percentage, the version stamp — is still the school's own data.
func LoadPolicy(db *store.DB, tenantID string, tiers []domain.FeeTier) (domain.CancellationPolicy, int, error) {
	var p domain.CancellationPolicy
	var version int
	var feeType, noShowType string

	err := db.QueryRow(`
		SELECT notice_hours, fee_type, fee_value,
		       no_show_fee_type, no_show_fee_value,
		       instructor_cancel_refund_percent, version
		FROM cancellation_policy WHERE tenant_id = ?`, tenantID,
	).Scan(&p.NoticeHours, &feeType, &p.FeeValue,
		&noShowType, &p.NoShowFeeValue, &p.InstructorCancelRefundPercent, &version)
	p.Tiers = tiers

	if errors.Is(err, sql.ErrNoRows) {
		// A school with no policy row charges nothing and credits in full.
		// Inventing a fee for a business that never configured one would be
		// charging a customer for our own missing data.
		return domain.CancellationPolicy{Tiers: tiers, InstructorCancelRefundPercent: 100}, 0, nil
	}
	if err != nil {
		return p, 0, err
	}

	p.FeeType = domain.FeeType(feeType)
	p.NoShowFeeType = domain.FeeType(noShowType)
	return p, version, nil
}

// commit writes the cancellation, the credit and the status change as one
// unit. Either all three land or none do — otherwise a failure partway
// through leaves a booking that is cancelled but never credited.
//
// The unique index on cancellations.booking_id is what makes this
// idempotent: a second attempt violates it and aborts the whole
// transaction, rather than crediting the customer twice.
func commit(db *store.DB, b Booking, by Actor, noticeHours, fee, credited float64,
	policyVersion int, newStatus, note, reason string) error {

	err := db.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`
			INSERT INTO cancellations (
				id, booking_id, cancelled_by, notice_hours,
				fee_amount, credited_amount, policy_version, reason
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			domain.NewID(), b.ID, string(by), noticeHours,
			fee, credited, policyVersion, nullIfEmpty(reason),
		); err != nil {
			return err
		}

		if credited > 0 {
			if _, err := tx.Exec(`
				INSERT INTO account_credits (
					id, tenant_id, client_id, amount, type,
					source_booking_id, non_cash, note
				) VALUES (?, ?, ?, ?, 'credit', ?, 1, ?)`,
				domain.NewID(), b.TenantID, b.ClientID, credited, b.ID, note,
			); err != nil {
				return err
			}
		}

		_, err := tx.Exec("UPDATE bookings SET status = ? WHERE id = ?", newStatus, b.ID)
		return err
	})

	if err != nil && isUniqueViolation(err) {
		return ErrAlreadyCancelled
	}
	return err
}

// isUniqueViolation recognises the constraint failure that means this
// booking was already cancelled.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	// The pure-Go driver reports this in the message rather than a typed
	// code, so match on the text SQLite itself produces.
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "constraint failed")
}

// CancelAsClient is a customer calling off their own booking.
//
// The cancellation policy applies: inside the notice window they forfeit the
// fee, outside it they are credited in full. They accepted those terms, which
// is why this credits rather than refunding the card.
func CancelAsClient(db *store.DB, bookingID string, now time.Time, tz string,
	tiers []domain.FeeTier) (Outcome, error) {

	b, err := loadCancellable(db, bookingID)
	if err != nil {
		return Outcome{}, err
	}

	policy, version, err := LoadPolicy(db, b.TenantID, tiers)
	if err != nil {
		return Outcome{}, err
	}

	notice := domain.HoursUntil(b.StartTime, tz, now)
	fee := domain.CancellationFee(policy, b.Price, notice)
	credited := b.Price - fee

	note := "Cancelled booking"
	if fee > 0 {
		note = fmt.Sprintf("Cancelled booking, less a $%.2f fee", fee)
	}
	if err := commit(db, b, ByClient, notice, fee, credited, version, "cancelled", note, ""); err != nil {
		return Outcome{}, err
	}

	balance, _ := AvailableBalance(db, b.TenantID, b.ClientID)
	return Outcome{b.ID, fee, credited, balance, "", false}, nil
}

// CancelAsSchool is the school calling a booking off — sick leave, a staff
// member leaving, a job it cannot reach.
//
// Unconditional: the policy is bypassed entirely and the customer gets
// everything back. None of it is their doing.
func CancelAsSchool(db *store.DB, bookingID string, by Actor, reason string,
	now time.Time, tz string, tiers []domain.FeeTier) (Outcome, error) {

	b, err := loadCancellable(db, bookingID)
	if err != nil {
		return Outcome{}, err
	}

	policy, version, err := LoadPolicy(db, b.TenantID, tiers)
	if err != nil {
		return Outcome{}, err
	}

	notice := domain.HoursUntil(b.StartTime, tz, now)
	credited := domain.InstructorCancelCredit(policy, b.Price)

	note := "Cancelled by the school"
	if reason != "" {
		note = "Cancelled by the school — " + reason
	}
	if err := commit(db, b, by, notice, 0, credited, version, "cancelled", note, reason); err != nil {
		return Outcome{}, err
	}

	balance, _ := AvailableBalance(db, b.TenantID, b.ClientID)
	return Outcome{b.ID, 0, credited, balance, reason, true}, nil
}

// MarkNoShow records that the customer did not turn up.
//
// The no-show fee always applies: by the time anyone can mark this, the
// appointment has already passed, so there is no notice left to give.
func MarkNoShow(db *store.DB, bookingID string, now time.Time, tz string,
	tiers []domain.FeeTier) (Outcome, error) {

	b, err := loadCancellable(db, bookingID)
	if err != nil {
		return Outcome{}, err
	}

	policy, version, err := LoadPolicy(db, b.TenantID, tiers)
	if err != nil {
		return Outcome{}, err
	}

	fee := domain.NoShowFee(policy, b.Price)
	credited := b.Price - fee
	notice := domain.HoursUntil(b.StartTime, tz, now)

	note := "Marked as a no-show"
	if fee > 0 {
		note = fmt.Sprintf("Marked as a no-show, less a $%.2f fee", fee)
	}
	if err := commit(db, b, ByInstructor, notice, fee, credited, version, "no_show", note, ""); err != nil {
		return Outcome{}, err
	}

	balance, _ := AvailableBalance(db, b.TenantID, b.ClientID)
	return Outcome{b.ID, fee, credited, balance, "", false}, nil
}

// InRange lists a staff member's confirmed bookings across a span of dates,
// which is what leave has to confront the owner with before it is saved.
func InRange(db *store.DB, instructorID, fromDate, toDate string) ([]Booking, error) {
	rows, err := db.Query(`
		SELECT id, tenant_id, client_id, instructor_id, start_time, end_time, price, status
		FROM bookings
		WHERE instructor_id = ? AND status = 'confirmed'
		  AND start_time >= ? AND start_time <= ?
		ORDER BY start_time`,
		instructorID, fromDate, toDate+"T23:59",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Booking
	for rows.Next() {
		var b Booking
		if err := rows.Scan(&b.ID, &b.TenantID, &b.ClientID, &b.InstructorID,
			&b.StartTime, &b.EndTime, &b.Price, &b.Status); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// LeaveResult reports what bulk cancellation managed.
type LeaveResult struct {
	Cancelled int
	Failed    int
	Credited  float64
	// Done carries each cancellation's outcome so the caller can tell
	// the people it affected. Without it the summary said "3 bookings
	// cancelled and $210 credited back" to the owner and the three
	// customers heard nothing at all — the exact case this feature
	// exists for, an instructor off sick leaving learners to turn up to
	// a closed school.
	Done []Outcome
}

// CancelForLeave calls off everything in a date range.
//
// Each booking commits separately, not in one transaction: one failure — a
// customer who cancelled a second earlier — must not roll back the other
// forty. It reports how many failed rather than pretending they all worked.
//
// Every leave cancellation is a *school* cancellation: full credit, no fee.
// None of it is the customer's doing.
func CancelForLeave(db *store.DB, instructorID, fromDate, toDate string,
	by Actor, now time.Time, tz string, tiers []domain.FeeTier) (LeaveResult, error) {

	list, err := InRange(db, instructorID, fromDate, toDate)
	if err != nil {
		return LeaveResult{}, err
	}

	var res LeaveResult
	for _, b := range list {
		out, err := CancelAsSchool(db, b.ID, by, "", now, tz, tiers)
		if err != nil {
			res.Failed++
			continue
		}
		res.Cancelled++
		res.Credited += out.Credited
		res.Done = append(res.Done, out)
	}
	return res, nil
}
