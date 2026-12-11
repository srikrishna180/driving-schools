package web

import (
	"context"
	"log/slog"
	"net/url"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
)

// afterCancellation does the two things every cancellation owes somebody:
// tell the customer, and tell whoever was waiting for that day.
//
// Neither happened. email.Cancellation and the waitlist's WaitingFor and
// MarkNotified were all written and none of them was ever called, so a
// school cancelling a lesson told the customer nothing — they found out
// by turning up — and the waiting list was write-only: people joined it
// and were never contacted.
//
// Runs after the cancellation has committed, and never returns an error.
// The money has already moved; a bounced email must not unwind it.
func (s *Server) afterCancellation(ctx context.Context, bookingID string, out booking.Outcome) {
	ctx = context.WithoutCancel(ctx)

	_, schoolName, tz, err := s.tenant()
	if err != nil {
		slog.Error("cancellation notices: cannot read the school", "err", err)
		return
	}

	var clientName, clientEmail, startTime, instructorID string
	err = s.db.QueryRow(`
		SELECT coalesce(c.name, ''), coalesce(c.email, ''),
		       b.start_time, b.instructor_id
		FROM bookings b JOIN clients c ON c.id = b.client_id
		WHERE b.id = ?`, bookingID).
		Scan(&clientName, &clientEmail, &startTime, &instructorID)
	if err != nil {
		slog.Error("cancellation notices: cannot read the booking",
			"booking", bookingID, "err", err)
		return
	}

	if clientEmail != "" {
		go s.mail.Send(ctx, email.Cancellation(email.Booking{
			ClientName:  clientName,
			ClientEmail: clientEmail,
			SchoolName:  schoolName,
			StartTime:   domain.FormatDateTimeLong(startTime),
		}, "lesson", out.FeeAmount, out.Credited, out.NewBalance,
			out.BySchool, out.Reason))
	}

	s.notifyWaitlist(ctx, instructorID, startTime[:10], schoolName, tz)
}

// notifyWaitlist tells everybody holding a place for that instructor and
// date that something has come free.
//
// Each entry is stamped before the mail goes out, so a second
// cancellation the same day does not email the same person again — being
// told twice about a slot somebody else already took is worse than not
// being told.
func (s *Server) notifyWaitlist(ctx context.Context, instructorID, date, schoolName, tz string) {
	waiting, err := booking.WaitingFor(s.db, instructorID, date)
	if err != nil {
		slog.Error("waiting list: cannot read it", "date", date, "err", err)
		return
	}
	if len(waiting) == 0 {
		return
	}

	bookURL := ""
	if s.appURL != "" {
		bookURL = s.appURL + "/book?instructor=" + url.QueryEscape(instructorID) +
			"&date=" + url.QueryEscape(date)
	}
	label := domain.FormatDateLong(date)

	for _, w := range waiting {
		if w.Email == "" {
			continue
		}
		// Claim before sending, exactly as the reminders do. The other
		// order emails them and may then fail to record it, and the next
		// cancellation emails them again.
		if err := booking.MarkNotified(s.db, w.ID, s.now()); err != nil {
			slog.Error("waiting list: cannot mark notified", "entry", w.ID, "err", err)
			continue
		}
		go s.mail.Send(ctx, email.SlotOpened(
			w.Email, w.ClientName, schoolName, "lesson", label, bookURL))
	}
	slog.Info("waiting list notified", "date", date, "people", len(waiting))
}
