package web

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/calendar"
	"github.com/srikrishna180/driving-schools/internal/domain"
)

// How far either side of today the feed reaches. Far enough back that a
// subscriber syncing after a week off still sees what happened, far enough
// forward to cover the booking window.
const (
	feedBackDays    = 30
	feedForwardDays = 180
)

// handleCalendarFeed serves one staff member's appointments as ICS.
//
// Authenticated by the token in the URL, not by a session: a calendar app
// cannot log in. That makes the URL itself the credential, which is why the
// token is constant-time compared and why the page that shows it says to
// keep it private.
func (s *Server) handleCalendarFeed(w http.ResponseWriter, r *http.Request) {
	// The path is "/calendar/{id}.ics", so the extension comes off here
	// rather than being a separate route.
	instructorID := strings.TrimSuffix(r.PathValue("id"), ".ics")
	token := r.URL.Query().Get("token")

	if instructorID == "" || !calendar.TokenValid(s.secret, instructorID, token) {
		// 404, not 401: a wrong token should not confirm that the
		// instructor exists, and a calendar app has no way to re-prompt.
		http.NotFound(w, r)
		return
	}

	_, schoolName, tz, err := s.tenant()
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}

	today := domain.TodayIn(tz, s.now())
	from := domain.AddDays(today, -feedBackDays)
	to := domain.AddDays(today, feedForwardDays)

	// Cancelled bookings are included deliberately — see calendar.Build.
	rows, err := s.db.Query(`
		SELECT b.id, b.start_time, b.end_time, c.name,
		       coalesce(b.service_address, ''), b.status
		FROM bookings b JOIN clients c ON c.id = b.client_id
		WHERE b.instructor_id = ?
		  AND b.status IN ('confirmed', 'cancelled')
		  AND b.start_time >= ? AND b.start_time <= ?
		ORDER BY b.start_time`,
		instructorID, from, to+"T23:59")
	if err != nil {
		slog.Error("calendar feed query failed", "err", err)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	defer rows.Close()

	var events []calendar.Event
	for rows.Next() {
		var e calendar.Event
		var clientName, status string
		if err := rows.Scan(&e.ID, &e.StartTime, &e.EndTime,
			&clientName, &e.Location, &status); err != nil {
			slog.Error("calendar feed scan failed", "err", err)
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		e.Summary = calendar.Summary(clientName, "lesson")
		e.Cancelled = status == "cancelled"
		events = append(events, e)
	}

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	// Named so a download lands with a sensible filename, though a
	// subscriber never sees it.
	w.Header().Set("Content-Disposition", `inline; filename="schedule.ics"`)
	// Calendars poll on their own schedule; telling a proxy to hold a copy
	// would make a cancellation arrive even later than it already does.
	w.Header().Set("Cache-Control", "no-store")

	w.Write([]byte(calendar.Build(schoolName, tz, events, s.now())))
}
