package booking

import (
	"database/sql"
	"errors"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Moving a booking is NOT cancel-and-rebook.
//
// The row is updated in place, inside the same BEGIN IMMEDIATE clash check
// that creating one uses, so the booking keeps its id, its price and its
// Stripe reference — and no cancellation fee applies. Cancelling and
// rebooking would charge a fee, mint a new id that breaks the guest link
// already in their inbox, and lose the payment reference a refund needs.

// ErrTooLateToMove means the notice window has passed.
//
// Customers must give the same notice to move as to cancel. Without that,
// moving a lesson to next year and cancelling it there is a way around the
// cancellation policy.
var ErrTooLateToMove = &CancelError{msg: "It's too late to move this booking. Please call us."}

// Reschedule moves a confirmed booking to a new time.
func Reschedule(db *store.DB, bookingID, newStart, newEnd string,
	byStaff bool, now time.Time, tz string, tiers []domain.FeeTier) error {

	b, err := loadCancellable(db, bookingID)
	if err != nil {
		return err
	}

	// Staff move bookings for operational reasons and are not bound by the
	// customer's notice window; a customer is.
	if !byStaff {
		policy, _, err := LoadPolicy(db, b.TenantID, tiers)
		if err != nil {
			return err
		}
		// The window is the widest tier, not the flat NoticeHours field,
		// which a tiered policy leaves unused. Reading the wrong one would
		// let a customer move a booking inside the window for free, and
		// moving must cost the same notice as cancelling or it becomes the
		// way around the policy.
		if domain.HoursUntil(b.StartTime, tz, now) < domain.NoticeWindow(policy) {
			return ErrTooLateToMove
		}
	}

	if domain.IsPast(newStart, tz, now) {
		return cancelErr("That time has already passed.")
	}

	return db.Tx(func(tx *sql.Tx) error {
		// The same clash check as creating a booking, and for the same
		// reason: two people moving into one slot would otherwise both win.
		// The booking being moved is excluded, or it clashes with itself.
		var clash string
		err := tx.QueryRow(`
			SELECT id FROM bookings
			WHERE instructor_id = ? AND status = 'confirmed' AND id != ?
			  AND start_time < ? AND end_time > ?
			LIMIT 1`,
			b.InstructorID, b.ID, newEnd, newStart,
		).Scan(&clash)

		switch {
		case err == nil:
			return ErrSlotUnavailable
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}

		_, err = tx.Exec(
			"UPDATE bookings SET start_time = ?, end_time = ? WHERE id = ?",
			newStart, newEnd, b.ID)
		return err
	})
}
