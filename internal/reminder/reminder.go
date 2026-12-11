// Package reminder emails people the day before their lesson.
//
// The terms page has always said "you agree that we can send you booking
// reminders" and nothing ever sent one. This is that, and it is the one
// piece of the app that does work nobody asked it to do, so it is written
// to be dull: it claims each booking before sending, it never sends twice,
// and a failure is logged and dropped rather than retried into a loop.
//
// It is in-process rather than a cron entry or a queue. This app is one
// binary per customer on a small box; a second moving part to install and
// monitor would be a worse trade than a goroutine with a ticker.
package reminder

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
)

// Due is one booking that wants a reminder.
type Due struct {
	BookingID   string
	ClientName  string
	ClientEmail string
	StartTime   string
	Address     string
	Instructor  string
}

// Sender finds and sends reminders.
type Sender struct {
	DB         *sql.DB
	Mail       email.Sender
	SchoolName string
	Timezone   string
	// BookingWord is what this deployment calls a booking — "lesson" for a
	// driving school, "appointment" for a clinic. Wording is presentation,
	// so it is given rather than decided here.
	BookingWord string
	// LeadHours is how far ahead to remind. A day is the useful distance:
	// long enough to rearrange, short enough to still be true.
	LeadHours float64
	// Now is injectable so a test does not depend on the wall clock.
	Now func() time.Time
}

// Run sends every reminder that is due, returning how many went out.
//
// Safe to call as often as you like: a booking is claimed by stamping
// reminder_sent_at inside a conditional UPDATE, so two overlapping runs —
// or a restart mid-pass — cannot email the same person twice.
func (s *Sender) Run(ctx context.Context) int {
	now := s.now()
	due, err := s.find(now)
	if err != nil {
		slog.Error("looking for reminders to send", "err", err)
		return 0
	}

	var sent int
	for _, d := range due {
		// Claim first, send second. The other order would email the
		// customer and then possibly fail to record it, which on the next
		// tick emails them again — and a duplicate reminder is worse than
		// a missing one, because it makes people doubt the first.
		claimed, err := s.claim(d.BookingID, now)
		if err != nil {
			slog.Error("claiming a reminder", "booking", d.BookingID, "err", err)
			continue
		}
		if !claimed {
			continue // somebody else got there first
		}

		s.Mail.Send(ctx, email.Reminder(email.Booking{
			ClientName:  d.ClientName,
			ClientEmail: d.ClientEmail,
			SchoolName:  s.SchoolName,
			StartTime:   domain.FormatDateTimeLong(d.StartTime),
			Address:     d.Address,
		}, s.BookingWord, d.Instructor, s.whenWord(d.StartTime, now)))
		sent++
	}

	if sent > 0 {
		slog.Info("reminders sent", "count", sent)
	}
	return sent
}

// find returns confirmed bookings starting within the lead window that
// have not been reminded and have somewhere to write to.
//
// The window has a floor as well as a ceiling: without one, a booking made
// an hour before the lesson would be "due" and the customer would get a
// reminder for something they just arranged. A lesson booked inside the
// window is simply never reminded, which is right — they know.
func (s *Sender) find(now time.Time) ([]Due, error) {
	rows, err := s.DB.Query(`
		SELECT b.id, c.name, c.email, b.start_time,
		       COALESCE(b.service_address, ''), COALESCE(i.name, '')
		FROM bookings b
		JOIN clients c ON c.id = b.client_id
		LEFT JOIN instructors i ON i.id = b.instructor_id
		WHERE b.status = 'confirmed'
		  AND b.reminder_sent_at IS NULL
		  AND c.email IS NOT NULL AND c.email != ''
		  AND b.start_time > ?
		ORDER BY b.start_time`,
		domain.FromInstant(now, s.Timezone))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Due
	for rows.Next() {
		var d Due
		if err := rows.Scan(&d.BookingID, &d.ClientName, &d.ClientEmail,
			&d.StartTime, &d.Address, &d.Instructor); err != nil {
			return nil, err
		}

		// Wall-clock strings compare correctly as text but say nothing
		// about how far away they are, so the distance is asked of the
		// clock rather than computed from the string.
		hours := domain.HoursUntil(d.StartTime, s.Timezone, now)
		if hours <= 0 || hours > s.LeadHours {
			continue
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// claim marks a booking reminded, and reports whether this call is the one
// that did it.
func (s *Sender) claim(bookingID string, now time.Time) (bool, error) {
	res, err := s.DB.Exec(`
		UPDATE bookings SET reminder_sent_at = ?
		WHERE id = ? AND reminder_sent_at IS NULL`,
		now.UTC().Format(time.RFC3339), bookingID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// whenWord says whether a booking falls today or tomorrow, in the school's
// timezone.
//
// Not derived from how many hours away it is: the sender runs on a ticker,
// so a lesson at 11pm picked up at 3am the same morning is nineteen hours
// out and still today. Comparing the dates is the only thing that matches
// what the reader will call it.
func (s *Sender) whenWord(startTime string, now time.Time) string {
	if startTime[:10] == domain.TodayIn(s.Timezone, now) {
		return "today"
	}
	return "tomorrow"
}

func (s *Sender) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Every runs the sender on a ticker until ctx is cancelled.
//
// It runs once on start too: a box that reboots at 6am should not wait for
// the first tick before telling anybody about a 9am lesson.
func (s *Sender) Every(ctx context.Context, interval time.Duration) {
	s.Run(ctx)

	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Run(ctx)
		}
	}
}
