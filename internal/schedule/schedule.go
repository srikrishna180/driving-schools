// Package schedule edits a staff member's working week, time off and
// one-off hours.
//
// Operations, not HTTP: every function takes plain values and returns what
// happened, so the same logic serves a form post, an API call, or whatever
// front end comes next. Wording is the caller's job — the same outcome
// reads "lesson" to a driving school and "consultation" to a clinic.
package schedule

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Actor is who is asking, passed in rather than read from a session.
type Actor struct {
	InstructorID string
	TenantID     string
	Role         string
}

func (a Actor) isOwner() bool { return a.Role == "owner" }

// Failure is a refusal worth showing the person, not a crash.
type Failure struct{ Message string }

func (f *Failure) Error() string { return f.Message }

func refuse(format string, a ...any) error {
	return &Failure{Message: fmt.Sprintf(format, a...)}
}

// Weekday is one day of the working week, Monday first — the way a week is
// actually read, rather than the database's Sunday-first numbering.
type Weekday struct {
	DayOfWeek int // 0 = Sunday, matching the column
	Name      string
	Short     string
}

var Week = []Weekday{
	{1, "Monday", "Mon"}, {2, "Tuesday", "Tue"}, {3, "Wednesday", "Wed"},
	{4, "Thursday", "Thu"}, {5, "Friday", "Fri"}, {6, "Saturday", "Sat"},
	{0, "Sunday", "Sun"},
}

// DayInput is one weekday as a form describes it, before validation.
type DayInput struct {
	DayOfWeek   int
	Working     bool
	StartTime   string
	EndTime     string
	SlotMinutes int
	WantsBreak  bool
	BreakStart  string
	BreakEnd    string
}

// resolveTarget decides whether this person may change that schedule.
//
// Owners act for anyone in their school; everyone else only for themselves.
// Checked here rather than in a handler so an API or a future front end
// inherits the same rule instead of reimplementing it.
func resolveTarget(db *store.DB, a Actor, id string) error {
	if id == "" {
		return refuse("Choose whose schedule to change.")
	}
	if !a.isOwner() && id != a.InstructorID {
		return refuse("You can only change your own schedule.")
	}
	var tenantID string
	err := db.QueryRow("SELECT tenant_id FROM instructors WHERE id = ?", id).Scan(&tenantID)
	if errors.Is(err, sql.ErrNoRows) || tenantID != a.TenantID {
		return refuse("Staff member not found.")
	}
	return err
}

// SaveWeek replaces a whole working week.
//
// Validated in full before anything is written, so a typo on Friday cannot
// leave Monday saved and Friday not. Replaced wholesale rather than diffed:
// the form always submits every day, and a day left unticked simply has no
// row.
func SaveWeek(db *store.DB, a Actor, instructorID string, days []DayInput) (int, error) {
	if err := resolveTarget(db, a, instructorID); err != nil {
		return 0, err
	}

	type row struct {
		dow                  int
		start, end           string
		slot                 int
		breakStart, breakEnd any
	}
	var parsed []row

	for _, d := range days {
		if !d.Working {
			continue
		}
		name := "That day"
		for _, w := range Week {
			if w.DayOfWeek == d.DayOfWeek {
				name = w.Name
			}
		}

		if d.StartTime == "" || d.EndTime == "" {
			return 0, refuse("%s: enter both a start and a finish time.", name)
		}
		if d.StartTime >= d.EndTime {
			return 0, refuse("%s: the finish time must be after the start time.", name)
		}

		r := row{dow: d.DayOfWeek, start: d.StartTime, end: d.EndTime, slot: d.SlotMinutes}

		if d.WantsBreak {
			if d.BreakStart == "" || d.BreakEnd == "" {
				return 0, refuse("%s: enter when the break starts and ends.", name)
			}
			if d.BreakStart >= d.BreakEnd {
				return 0, refuse("%s: the break must end after it starts.", name)
			}
			// A break outside working hours would silently do nothing,
			// which looks saved and is not.
			if d.BreakStart < d.StartTime || d.BreakEnd > d.EndTime {
				return 0, refuse("%s: the break has to sit inside the working hours.", name)
			}
			r.breakStart, r.breakEnd = d.BreakStart, d.BreakEnd
		}

		parsed = append(parsed, r)
	}

	err := db.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			"DELETE FROM availability_templates WHERE instructor_id = ?", instructorID); err != nil {
			return err
		}
		for _, r := range parsed {
			if _, err := tx.Exec(`
				INSERT INTO availability_templates (
					id, tenant_id, instructor_id, day_of_week,
					start_time, end_time, slot_minutes, break_start, break_end
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				domain.NewID(), a.TenantID, instructorID, r.dow,
				r.start, r.end, r.slot, r.breakStart, r.breakEnd,
			); err != nil {
				return err
			}
		}
		return nil
	})

	return len(parsed), err
}

// DatesInRange lists every date from..to inclusive.
//
// Capped at a year so a mistyped year cannot try to write decades of rows —
// the kind of input that turns a typo into a table scan.
func DatesInRange(from, to string) ([]string, error) {
	if to < from {
		return nil, refuse("The last day must be on or after the first, within a year.")
	}
	var out []string
	for d := from; d <= to; d = domain.AddDays(d, 1) {
		out = append(out, d)
		if len(out) > 366 {
			return nil, refuse("The last day must be on or after the first, within a year.")
		}
	}
	return out, nil
}

// TimeOffInput describes time away from work.
type TimeOffInput struct {
	InstructorID string
	Date         string
	// Blank means a single day; a holiday sets the end date.
	UntilDate string
	AllDay    bool
	StartTime string
	EndTime   string
	Reason    string
}

// AddTimeOff records time off and reports which dates it covered.
//
// Note what this does NOT do: it does not cancel anything. Time off only
// stops *new* bookings, so an instructor off sick for three weeks still has
// every existing customer turning up. Deciding what happens to those is the
// caller's job, because it is a question for the owner — cancel and credit
// everyone, or keep them — not something to do silently.
func AddTimeOff(db *store.DB, a Actor, in TimeOffInput) ([]string, error) {
	if err := resolveTarget(db, a, in.InstructorID); err != nil {
		return nil, err
	}

	if in.Date == "" {
		return nil, refuse("Pick a date to take off.")
	}
	if !in.AllDay {
		if in.StartTime == "" || in.EndTime == "" {
			return nil, refuse("Enter the hours off, or tick the whole day.")
		}
		if in.StartTime >= in.EndTime {
			return nil, refuse("The finish time must be after the start time.")
		}
	}

	until := in.UntilDate
	if until == "" {
		until = in.Date
	}
	dates, err := DatesInRange(in.Date, until)
	if err != nil {
		return nil, err
	}

	// One group id across the range, so the screen can show "Mon 21 Dec to
	// Fri 1 Jan" as the single entry the user typed rather than twelve
	// identical lines — and remove it the same way.
	groupID := domain.NewID()

	err = db.Tx(func(tx *sql.Tx) error {
		for _, d := range dates {
			// NULL start and end mean the whole day. Anything reading this
			// table has to handle that, or a dentist appointment silently
			// wipes the day.
			var start, end any
			if !in.AllDay {
				start, end = in.StartTime, in.EndTime
			}
			if _, err := tx.Exec(`
				INSERT INTO blocked_dates (
					id, tenant_id, instructor_id, date,
					start_time, end_time, reason, group_id
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				domain.NewID(), a.TenantID, in.InstructorID, d,
				start, end, nullIfBlank(in.Reason), groupID,
			); err != nil {
				return err
			}
		}
		return nil
	})

	return dates, err
}

// ExtraHoursInput opens up time the weekly template does not cover.
type ExtraHoursInput struct {
	InstructorID string
	Date         string
	UntilDate    string
	StartTime    string
	EndTime      string
	SlotMinutes  int
	Note         string
}

// AddExtraHours is the mirror image of time off: a one-off Sunday, or a
// late finish. Time off still wins over it.
func AddExtraHours(db *store.DB, a Actor, in ExtraHoursInput) ([]string, error) {
	if err := resolveTarget(db, a, in.InstructorID); err != nil {
		return nil, err
	}
	if in.Date == "" || in.StartTime == "" || in.EndTime == "" {
		return nil, refuse("Pick a date and the hours you're available.")
	}
	if in.StartTime >= in.EndTime {
		return nil, refuse("The finish time must be after the start time.")
	}

	until := in.UntilDate
	if until == "" {
		until = in.Date
	}
	dates, err := DatesInRange(in.Date, until)
	if err != nil {
		return nil, err
	}

	groupID := domain.NewID()
	err = db.Tx(func(tx *sql.Tx) error {
		for _, d := range dates {
			if _, err := tx.Exec(`
				INSERT INTO extra_availability (
					id, tenant_id, instructor_id, date,
					start_time, end_time, slot_minutes, note, group_id
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				domain.NewID(), a.TenantID, in.InstructorID, d,
				in.StartTime, in.EndTime, in.SlotMinutes,
				nullIfBlank(in.Note), groupID,
			); err != nil {
				return err
			}
		}
		return nil
	})
	return dates, err
}

// Remove deletes a time-off or extra-hours entry.
//
// table is "blocked_dates" or "extra_availability" — chosen from a fixed
// set by the caller, never interpolated from a request.
func Remove(db *store.DB, a Actor, table, id string) error {
	if table != "blocked_dates" && table != "extra_availability" {
		return refuse("Unknown entry.")
	}

	var tenantID, instructorID string
	var groupID sql.NullString
	err := db.QueryRow(
		"SELECT tenant_id, instructor_id, group_id FROM "+table+" WHERE id = ?", id,
	).Scan(&tenantID, &instructorID, &groupID)

	if errors.Is(err, sql.ErrNoRows) || tenantID != a.TenantID {
		return refuse("That entry no longer exists.")
	}
	if err != nil {
		return err
	}
	if !a.isOwner() && instructorID != a.InstructorID {
		return refuse("You can only change your own schedule.")
	}

	// Remove every day the user entered as one range, not just this row —
	// they added "Mon to Fri" and expect to remove the same thing.
	if groupID.Valid && groupID.String != "" {
		_, err = db.Exec("DELETE FROM "+table+" WHERE group_id = ?", groupID.String)
	} else {
		_, err = db.Exec("DELETE FROM "+table+" WHERE id = ?", id)
	}
	return err
}

func nullIfBlank(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Clash is an existing booking that proposed time off would strand.
type Clash struct {
	ID         string
	StartTime  string
	ClientName string
	Price      float64
}

// ClashesFor lists confirmed bookings inside a proposed whole-day absence.
//
// Called BEFORE the time off is written. Time off only hides future slots —
// it cancels nothing — so saving it silently leaves every already-booked
// customer turning up to a closed school. The owner has to be shown what is
// in the way and choose.
//
// Part-day time off deliberately skips this: it is a dentist appointment,
// not leave.
//
// The range never reaches backwards. Time off can legitimately be recorded
// for a past date, but a lesson that has already been taught must not be
// offered for cancellation and refund because of it.
func ClashesFor(db *store.DB, instructorID, from, to, today string) ([]Clash, error) {
	if from < today {
		from = today
	}
	if to < from {
		return nil, nil
	}

	rows, err := db.Query(`
		SELECT b.id, b.start_time, c.name, b.price
		FROM bookings b JOIN clients c ON c.id = b.client_id
		WHERE b.instructor_id = ? AND b.status = 'confirmed'
		  AND b.start_time >= ? AND b.start_time <= ?
		ORDER BY b.start_time`,
		instructorID, from, to+"T23:59")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Clash
	for rows.Next() {
		var c Clash
		if err := rows.Scan(&c.ID, &c.StartTime, &c.ClientName, &c.Price); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
