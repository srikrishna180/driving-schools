package booking

import (
	"database/sql"

	"github.com/srikrishna180/driving-schools/internal/store"
)

// Rules are the scheduling numbers the owner can change for themselves.
//
// Each is nullable in the database and falls back to what the binary
// ships with, so a school that never touches them behaves exactly as it
// did and there is nothing to seed or migrate.
type Rules struct {
	MinimumNoticeHours  float64
	BookingWindowDays   int
	TravelBufferMinutes int
}

// LoadRules reads the overrides, falling back to the given defaults.
func LoadRules(db *store.DB, tenantID string, def Rules) (Rules, error) {
	var notice sql.NullFloat64
	var window, buffer sql.NullInt64
	err := db.QueryRow(`
		SELECT minimum_notice_hours, booking_window_days, travel_buffer_minutes
		FROM tenants WHERE id = ?`, tenantID).Scan(&notice, &window, &buffer)
	if err != nil {
		return def, err
	}

	out := def
	if notice.Valid {
		out.MinimumNoticeHours = notice.Float64
	}
	if window.Valid {
		out.BookingWindowDays = int(window.Int64)
	}
	if buffer.Valid {
		out.TravelBufferMinutes = int(buffer.Int64)
	}
	return out, nil
}

// SaveRules writes all three. They are saved together because they are
// edited together on one form, and a partial write would leave the
// page disagreeing with the database.
func SaveRules(db *store.DB, tenantID string, r Rules) error {
	_, err := db.Exec(`
		UPDATE tenants SET minimum_notice_hours = ?, booking_window_days = ?,
		                   travel_buffer_minutes = ?
		WHERE id = ?`,
		r.MinimumNoticeHours, r.BookingWindowDays, r.TravelBufferMinutes, tenantID)
	return err
}

// ValidateRules refuses numbers that would quietly break the booking
// page, and says why in words the owner can act on.
//
// The ceilings are not arbitrary: they are the point past which the
// setting stops doing what its name says. A notice period longer than
// the booking window leaves nothing bookable at all, which looks like
// an outage rather than a setting.
func ValidateRules(r Rules) string {
	switch {
	case r.MinimumNoticeHours < 0:
		return "Notice can't be negative."
	case r.MinimumNoticeHours > 24*14:
		return "Two weeks' notice is the most you can ask for."
	case r.BookingWindowDays < 1:
		return "People need at least one day they can book."
	case r.BookingWindowDays > 365:
		return "A year ahead is the furthest you can open the diary."
	case r.TravelBufferMinutes < 0:
		return "Travel time can't be negative."
	case r.TravelBufferMinutes > 240:
		return "Four hours between lessons is the most you can set aside."
	case r.MinimumNoticeHours > float64(r.BookingWindowDays)*24:
		// Otherwise every slot inside the window is too soon to book and
		// the calendar is empty with no explanation.
		return "That much notice leaves nothing inside your booking window, so nobody could book at all."
	}
	return ""
}
