package booking

import (
	"time"

	"github.com/srikrishna180/driving-schools/internal/store"
)

// Insights is the handful of numbers that answer an owner's questions.
//
// Deliberately few. The owner of a four-instructor school was sent to a
// product analytics tool and could not find anything in it: the problem
// was never that the data was missing, it was that nothing said which
// numbers mattered. Every figure here earns its place by changing a
// decision — whether to advertise, whether to take somebody on, whether
// the cancellation policy is working.
//
// Computed from this app's own tables, not from the analytics tool.
// These are facts about bookings and money, and the database holds them
// exactly; an analytics product only knows what a browser told it,
// which misses every booking taken over the phone.
type Insights struct {
	// The month being shown, and the one it is compared against.
	MonthLabel string
	PrevLabel  string

	Taught      Comparison // lessons that happened
	Money       Comparison // what was charged for them
	NewPeople   Comparison // learners booking for the first time
	BookedAhead float64    // lessons in the diary from today on

	// Cancellations, and what they cost.
	Cancelled   int
	NoShows     int
	CancelRate  float64
	CreditedOut float64

	// Per instructor, this month, busiest first.
	Instructors []InstructorMonth

	// The twelve months behind this one, oldest first.
	Months []MonthPoint

	Retention Retention
	Cancels   CancelDetail
	Owed      Owed
	Demand    []DemandSlot
	Lengths   []LengthMix

	// The school as a whole.
	Capacity Capacity
}

// Comparison is a number against the same number last month.
//
// A bare count answers nothing — eighteen lessons is good or bad only
// against what came before — so nothing here is shown without its
// comparison.
type Comparison struct {
	Now  float64
	Prev float64
}

// Change is the difference as a percentage, or zero where last month
// was zero (any increase from nothing is infinite, which is not a
// useful thing to print).
func (c Comparison) Change() float64 {
	if c.Prev == 0 {
		return 0
	}
	return (c.Now - c.Prev) / c.Prev * 100
}

// Up and Down drive the arrow, and are both false when nothing moved.
func (c Comparison) Up() bool   { return c.Now > c.Prev }
func (c Comparison) Down() bool { return c.Now < c.Prev }

// Comparable says whether there is a previous month worth comparing to.
// A school in its first month should be told that, not shown a change
// of 0%.
func (c Comparison) Comparable() bool { return c.Prev > 0 }

type InstructorMonth struct {
	ID      string
	Name    string
	Lessons int
	Hours   float64
	Money   float64
	Capacity
}

// MonthTo returns the insights for the calendar month containing today.
//
// today is a wall-clock date in the school's timezone, like everything
// else here: "this month" is the month the school is in, not the month
// UTC happens to be in.
func MonthTo(db *store.DB, tenantID, today string) (Insights, error) {
	in := Insights{}

	month := today[:7]     // "2026-12"
	start := month + "-01" // first of this month
	next := addMonths(month, 1) + "-01"
	prevStart := addMonths(month, -1) + "-01"

	in.MonthLabel = monthName(month)
	in.PrevLabel = monthName(addMonths(month, -1))

	// Taught: lessons that actually happened. A confirmed booking in
	// the future is not a lesson taught, and counting it would make
	// every month look better than it was until it arrived.
	taught := `status IN ('completed', 'no_show')`

	var err error
	if in.Taught.Now, err = count(db, tenantID, taught, start, next); err != nil {
		return in, err
	}
	if in.Taught.Prev, err = count(db, tenantID, taught, prevStart, start); err != nil {
		return in, err
	}

	// Money: what was charged for those lessons. Not "revenue" — a
	// lesson paid with account credit took no new money this month,
	// and the credit was paid for in some earlier one.
	if in.Money.Now, err = sum(db, tenantID, taught, start, next); err != nil {
		return in, err
	}
	if in.Money.Prev, err = sum(db, tenantID, taught, prevStart, start); err != nil {
		return in, err
	}

	// New people: whose first ever booking falls in the month. This is
	// the one that says whether advertising is working, as opposed to
	// regulars coming back.
	if in.NewPeople.Now, err = newClients(db, tenantID, start, next); err != nil {
		return in, err
	}
	if in.NewPeople.Prev, err = newClients(db, tenantID, prevStart, start); err != nil {
		return in, err
	}

	// Booked ahead: the diary from today on. The leading indicator —
	// the others describe a month that has already happened.
	if in.BookedAhead, err = count(db, tenantID,
		`status = 'confirmed'`, today, "9999"); err != nil {
		return in, err
	}

	cancelled, err := count(db, tenantID, `status = 'cancelled'`, start, next)
	if err != nil {
		return in, err
	}
	noShows, err := count(db, tenantID, `status = 'no_show'`, start, next)
	if err != nil {
		return in, err
	}
	in.Cancelled, in.NoShows = int(cancelled), int(noShows)

	// Out of everything that was ever going to be a lesson this month.
	if total := in.Taught.Now + cancelled; total > 0 {
		in.CancelRate = cancelled / total * 100
	}

	// What those cancellations gave back. Credits are a ledger, so a
	// credit granted is a positive amount.
	db.QueryRow(`
		SELECT COALESCE(SUM(ac.amount), 0) FROM account_credits ac
		WHERE ac.tenant_id = ? AND ac.amount > 0
		  AND ac.created_at >= ? AND ac.created_at < ?`,
		tenantID, start, next).Scan(&in.CreditedOut)

	if in.Instructors, err = byInstructor(db, tenantID, start, next); err != nil {
		return in, err
	}

	// Capacity runs to today, not to the end of the month: dividing
	// this month's lessons by a whole month of open hours would show
	// every school as half empty on the 15th.
	upto := addDaysStr(today, 1)
	for i := range in.Instructors {
		h, err := capacityFor(db, tenantID, in.Instructors[i].ID, start, upto)
		if err != nil {
			return in, err
		}
		in.Instructors[i].AvailableHours = h
		in.Instructors[i].TaughtHours = in.Instructors[i].Hours
		in.Capacity.AvailableHours += h
		in.Capacity.TaughtHours += in.Instructors[i].Hours
	}

	if in.Months, err = Trend(db, tenantID, today, 12); err != nil {
		return in, err
	}
	if in.Retention, err = retention(db, tenantID, start, next, today); err != nil {
		return in, err
	}
	if in.Cancels, err = cancelDetail(db, tenantID, start, next, tightestNotice(db, tenantID)); err != nil {
		return in, err
	}
	if in.Owed, err = owed(db, tenantID); err != nil {
		return in, err
	}
	if in.Demand, err = demand(db, tenantID, today); err != nil {
		return in, err
	}
	in.Lengths, err = lengthMix(db, tenantID, start, next)
	return in, err
}

// tightestNotice is the shortest window in the cancellation scale —
// the one the policy exists to catch. Zero when none is configured,
// which switches the late-notice count off rather than guessing.
func tightestNotice(db *store.DB, tenantID string) float64 {
	var h float64
	db.QueryRow(`SELECT COALESCE(MIN(within_hours), 0) FROM cancellation_tiers
	             WHERE tenant_id = ?`, tenantID).Scan(&h)
	return h
}

func count(db *store.DB, tenantID, where, from, to string) (float64, error) {
	var n float64
	err := db.QueryRow(`
		SELECT COUNT(*) FROM bookings
		WHERE tenant_id = ? AND `+where+`
		  AND start_time >= ? AND start_time < ?`,
		tenantID, from, to).Scan(&n)
	return n, err
}

func sum(db *store.DB, tenantID, where, from, to string) (float64, error) {
	var v float64
	err := db.QueryRow(`
		SELECT COALESCE(SUM(price), 0) FROM bookings
		WHERE tenant_id = ? AND `+where+`
		  AND start_time >= ? AND start_time < ?`,
		tenantID, from, to).Scan(&v)
	return v, err
}

// newClients counts people whose earliest booking of any kind falls in
// the window. Not the client row's created_at: a staff member can add
// somebody to the book months before they take a lesson.
func newClients(db *store.DB, tenantID, from, to string) (float64, error) {
	var n float64
	err := db.QueryRow(`
		SELECT COUNT(*) FROM (
			SELECT client_id, MIN(start_time) AS first_booking
			FROM bookings
			WHERE tenant_id = ? AND status != 'cancelled'
			GROUP BY client_id
		) WHERE first_booking >= ? AND first_booking < ?`,
		tenantID, from, to).Scan(&n)
	return n, err
}

func byInstructor(db *store.DB, tenantID, from, to string) ([]InstructorMonth, error) {
	// Driven from the staff list, not from the bookings: an instructor
	// who taught nothing this month still has open hours, and leaving
	// them out would quietly raise the school's utilisation to the
	// point where an empty diary could read as a full one. Deactivated
	// staff are excluded — their past lessons are history, and they
	// have no capacity now.
	rows, err := db.Query(`
		SELECT i.id, i.name,
		       COUNT(b.id),
		       COALESCE(SUM((julianday(b.end_time) - julianday(b.start_time)) * 24), 0),
		       COALESCE(SUM(b.price), 0)
		FROM instructors i
		LEFT JOIN bookings b
		       ON b.instructor_id = i.id
		      AND b.status IN ('completed', 'no_show')
		      AND b.start_time >= ? AND b.start_time < ?
		WHERE i.tenant_id = ? AND i.deactivated_at IS NULL
		GROUP BY i.id
		ORDER BY COUNT(b.id) DESC, i.name`, from, to, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []InstructorMonth
	for rows.Next() {
		var m InstructorMonth
		if err := rows.Scan(&m.ID, &m.Name, &m.Lessons, &m.Hours, &m.Money); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// addMonths shifts a "2026-12" string by whole months.
//
// Through time.Date rather than by hand: December plus one is next
// January, and the arithmetic for that is exactly the sort nobody gets
// right in a one-liner.
func addMonths(month string, n int) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return month
	}
	return t.AddDate(0, n, 0).Format("2006-01")
}

func monthName(month string) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return month
	}
	return t.Format("January 2006")
}
