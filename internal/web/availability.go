package web

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/calendar"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/schedule"
)

// dayView is one weekday as the form shows it, whether or not it is worked.
type dayView struct {
	schedule.Weekday
	Working     bool
	StartTime   string
	EndTime     string
	SlotMinutes int
	HasBreak    bool
	BreakStart  string
	BreakEnd    string
}

type entryView struct {
	ID        string
	Date      string
	UntilDate string
	StartTime string
	EndTime   string
	Note      string
	AllDay    bool
}

type availabilityView struct {
	Title       string
	SchoolName  string
	Staff       Staff
	Nav         string
	Week        []dayView
	TimeOff     []entryView
	ExtraHours  []entryView
	SlotLengths []int
	FeedURL     string
	// The staff member's own calendar, imported so its events block
	// bookings.
	ConnectedURL     string
	LastSyncedAt     string
	LastError        string
	SkippedRecurring int
	BusyCount        int
	Message          string
	Error            string
	// Clashes is set when whole-day time off would strand existing
	// bookings. Nothing has been written at that point.
	Clashes []schedule.Clash
	Pending schedule.TimeOffInput
}

func (s *Server) handleAvailability(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildAvailabilityView(staffFrom(r), availabilityView{})
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load the schedule.")
		return
	}
	s.renderApp(w, r, "availability", view, "availability")
}

func (s *Server) buildAvailabilityView(st Staff, base availabilityView) (availabilityView, error) {
	_, schoolName, _, err := s.tenant()
	if err != nil {
		return base, err
	}

	base.Title = "Availability"
	base.SchoolName = schoolName
	base.Staff = st
	base.Nav = "availability"
	base.FeedURL = s.appURL + "/calendar/" + st.InstructorID + ".ics?token=" +
		calendar.SignToken(s.secret, st.InstructorID)

	for _, svc := range s.school().Services {
		base.SlotLengths = append(base.SlotLengths, svc.Minutes)
	}

	// One row per weekday whether or not a template exists, so the form is
	// the whole week and an unticked day simply has no row.
	existing := map[int]dayView{}
	rows, err := s.db.Query(`
		SELECT day_of_week, start_time, end_time, slot_minutes,
		       coalesce(break_start, ''), coalesce(break_end, '')
		FROM availability_templates WHERE instructor_id = ?`, st.InstructorID)
	if err != nil {
		return base, err
	}
	for rows.Next() {
		var d dayView
		if err := rows.Scan(&d.DayOfWeek, &d.StartTime, &d.EndTime,
			&d.SlotMinutes, &d.BreakStart, &d.BreakEnd); err != nil {
			rows.Close()
			return base, err
		}
		d.Working = true
		d.HasBreak = d.BreakStart != "" && d.BreakEnd != ""
		existing[d.DayOfWeek] = d
	}
	rows.Close()

	for _, wd := range schedule.Week {
		d, ok := existing[wd.DayOfWeek]
		if !ok {
			// Sensible defaults for a day somebody is about to tick on.
			d = dayView{StartTime: "09:00", EndTime: "17:00",
				SlotMinutes: 60, BreakStart: "12:00", BreakEnd: "13:00"}
		}
		d.Weekday = wd
		base.Week = append(base.Week, d)
	}

	// The inbound feed, if one is connected.
	var connected, synced, lastErr sql.NullString
	err = s.db.QueryRow(`
		SELECT url, last_synced_at, last_error, skipped_recurring
		FROM calendar_feeds WHERE instructor_id = ?`, st.InstructorID,
	).Scan(&connected, &synced, &lastErr, &base.SkippedRecurring)
	if err == nil {
		base.ConnectedURL = connected.String
		base.LastSyncedAt = synced.String
		base.LastError = lastErr.String
		s.db.QueryRow("SELECT count(*) FROM external_busy WHERE instructor_id = ?",
			st.InstructorID).Scan(&base.BusyCount)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return base, err
	}

	base.TimeOff, err = s.loadEntries("blocked_dates", st.InstructorID, true)
	if err != nil {
		return base, err
	}
	base.ExtraHours, err = s.loadEntries("extra_availability", st.InstructorID, false)
	return base, err
}

// loadEntries reads time off or extra hours, collapsing a range back into
// the single entry the user typed.
func (s *Server) loadEntries(table, instructorID string, isTimeOff bool) ([]entryView, error) {
	col := "coalesce(note, '')"
	if isTimeOff {
		col = "coalesce(reason, '')"
	}
	// Future only: past entries are noise on a page about what happens next.
	_, _, tz, _ := s.tenant()
	today := domain.TodayIn(tz, s.now())

	rows, err := s.db.Query(`
		SELECT id, date, coalesce(start_time, ''), coalesce(end_time, ''), `+col+`,
		       coalesce(group_id, '')
		FROM `+table+`
		WHERE instructor_id = ? AND date >= ?
		ORDER BY date`, instructorID, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []entryView
	seen := map[string]int{}

	for rows.Next() {
		var e entryView
		var groupID string
		if err := rows.Scan(&e.ID, &e.Date, &e.StartTime, &e.EndTime, &e.Note, &groupID); err != nil {
			return nil, err
		}
		e.AllDay = e.StartTime == "" || e.EndTime == ""

		// Rows written together show as one entry — "Mon 21 Dec to Fri 1
		// Jan" rather than twelve identical lines.
		if groupID != "" {
			if at, ok := seen[groupID]; ok {
				if e.Date > out[at].Date {
					out[at].UntilDate = e.Date
				}
				continue
			}
			seen[groupID] = len(out)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// handleAvailabilitySave applies one change and re-renders the screen.
func (s *Server) handleAvailabilitySave(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, _, tz, _ := s.tenant()
	target := r.FormValue("instructorId")
	if target == "" {
		target = st.InstructorID
	}

	actor := schedule.Actor{InstructorID: st.InstructorID, TenantID: st.TenantID, Role: st.Role}
	view := availabilityView{}

	switch r.FormValue("intent") {
	case "save_week":
		days := make([]schedule.DayInput, 0, len(schedule.Week))
		for _, wd := range schedule.Week {
			n := strconv.Itoa(wd.DayOfWeek)
			slot, _ := strconv.Atoi(r.FormValue("slot-" + n))
			days = append(days, schedule.DayInput{
				DayOfWeek:   wd.DayOfWeek,
				Working:     r.FormValue("working-"+n) != "",
				StartTime:   r.FormValue("start-" + n),
				EndTime:     r.FormValue("end-" + n),
				SlotMinutes: slot,
				WantsBreak:  r.FormValue("break-"+n) != "",
				BreakStart:  r.FormValue("break-start-" + n),
				BreakEnd:    r.FormValue("break-end-" + n),
			})
		}
		saved, err := schedule.SaveWeek(s.db, actor, target, days)
		if err != nil {
			view.Error = err.Error()
		} else if saved == 0 {
			view.Message = "Saved — not working any day this week."
		} else {
			view.Message = plural(saved, "Saved — working 1 day a week.",
				"Saved — working %d days a week.")
		}

	case "add_time_off":
		in := schedule.TimeOffInput{
			InstructorID: target,
			Date:         r.FormValue("date"),
			UntilDate:    r.FormValue("untilDate"),
			AllDay:       r.FormValue("allDay") != "",
			StartTime:    r.FormValue("startTime"),
			EndTime:      r.FormValue("endTime"),
			Reason:       r.FormValue("reason"),
		}

		// Whole-day time off has to face the owner with what it strands
		// before anything is written. Confirmed means they have seen it.
		if in.AllDay && r.FormValue("confirmed") == "" {
			until := in.UntilDate
			if until == "" {
				until = in.Date
			}
			clashes, err := schedule.ClashesFor(s.db, target, in.Date, until,
				domain.TodayIn(tz, s.now()))
			if err == nil && len(clashes) > 0 {
				view.Clashes, view.Pending = clashes, in
				break
			}
		}

		dates, err := schedule.AddTimeOff(s.db, actor, in)
		if err != nil {
			view.Error = err.Error()
		} else {
			view.Message = plural(len(dates), "Time off added.",
				"Time off added for %d days.")
		}

	case "cancel_clashing":
		// The owner chose to call the lessons off. Every one is a *school*
		// cancellation — full credit, no fee. None of it is the customer's
		// doing.
		in := schedule.TimeOffInput{
			InstructorID: target,
			Date:         r.FormValue("date"),
			UntilDate:    r.FormValue("untilDate"),
			AllDay:       true,
			Reason:       r.FormValue("reason"),
		}
		until := in.UntilDate
		if until == "" {
			until = in.Date
		}
		res, err := booking.CancelForLeave(s.db, target, in.Date, until,
			actorFor(st), s.now(), tz, s.school().CancellationTiers)
		if err != nil {
			view.Error = "Couldn't cancel those bookings."
			break
		}
		// Tell each of them. Leave is the case where this matters most:
		// nobody cancelled their own lesson, so without a word they
		// arrive to a closed school.
		for _, out := range res.Done {
			s.afterCancellation(r.Context(), out.BookingID, out)
		}

		dates, err := schedule.AddTimeOff(s.db, actor, in)
		if err != nil {
			view.Error = err.Error()
			break
		}
		view.Message = plural(len(dates), "Time off added.", "Time off added for %d days.") +
			" " + plural(res.Cancelled, "1 booking cancelled", "%d bookings cancelled") +
			" and $" + strconv.FormatFloat(res.Credited, 'f', 2, 64) + " credited back."
		if res.Failed > 0 {
			view.Message += " " + plural(res.Failed,
				"1 could not be cancelled — check the bookings list.",
				"%d could not be cancelled — check the bookings list.")
		}

	case "add_extra":
		// The shortest lesson decides the grid these extra hours are cut
		// into. Guarded because the catalogue is owner-editable now and a
		// school mid-onboarding has nothing in it yet; an index straight
		// into the slice would panic on that one request.
		slot := 60
		if svcs := s.school().Services; len(svcs) > 0 {
			slot = svcs[0].Minutes
		}
		dates, err := schedule.AddExtraHours(s.db, actor, schedule.ExtraHoursInput{
			InstructorID: target,
			Date:         r.FormValue("date"),
			UntilDate:    r.FormValue("untilDate"),
			StartTime:    r.FormValue("startTime"),
			EndTime:      r.FormValue("endTime"),
			SlotMinutes:  slot,
			Note:         r.FormValue("note"),
		})
		if err != nil {
			view.Error = err.Error()
		} else {
			view.Message = plural(len(dates), "Extra hours added.",
				"Extra hours added for %d days.")
		}

	case "connect_calendar":
		res, err := calendar.Connect(r.Context(), s.db, st.TenantID, target,
			r.FormValue("feedUrl"), tz, s.now())
		if err != nil {
			view.Error = "Couldn't read that calendar — " + err.Error()
			break
		}
		view.Message = plural(res.Imported, "Calendar connected. 1 busy period imported.",
			"Calendar connected. %d busy periods imported.")
		if res.SkippedRecurring > 0 {
			// Admitted to rather than hidden: a missed monthly commitment
			// is a double booking waiting to happen.
			view.Message += " " + plural(res.SkippedRecurring,
				"1 repeating event couldn't be read and isn't blocking anything.",
				"%d repeating events couldn't be read and aren't blocking anything.")
		}

	case "sync_calendar":
		res, err := calendar.Sync(r.Context(), s.db, target, tz, s.now())
		if err != nil {
			view.Error = "Couldn't read that calendar — " + err.Error()
			break
		}
		view.Message = plural(res.Imported, "Synced. 1 busy period imported.",
			"Synced. %d busy periods imported.")

	case "disconnect_calendar":
		if err := calendar.Disconnect(s.db, target); err != nil {
			view.Error = "Couldn't disconnect that calendar."
			break
		}
		view.Message = "Calendar disconnected. Those times are free again."

	case "remove":
		table := "blocked_dates"
		if r.FormValue("kind") == "extra" {
			table = "extra_availability"
		}
		if err := schedule.Remove(s.db, actor, table, r.FormValue("id")); err != nil {
			view.Error = err.Error()
		} else {
			view.Message = "Removed."
		}

	default:
		fail(w, r, http.StatusBadRequest, "Unknown action.")
		return
	}

	full, err := s.buildAvailabilityView(st, view)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't reload the schedule.")
		return
	}
	// The whole screen re-renders: a change to the week moves what is
	// bookable, and patching one panel would leave the rest stale.
	renderNamed(w, r, "availability", full, http.StatusOK)
}

// plural picks a message and fills in the count.
//
// Wording lives here rather than in the service: the same outcome reads
// "lesson" to a driving school and "consultation" to a clinic.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}
