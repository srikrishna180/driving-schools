package booking

import (
	"time"

	"github.com/srikrishna180/driving-schools/internal/store"
)

// MonthPoint is one month on the trend.
type MonthPoint struct {
	Label   string // "Mar"
	Year    string
	Lessons int
	Money   float64
	// Partial marks the month still being lived through, so a bar that
	// is short because the month is young is not read as a collapse.
	Partial bool
}

// Trend is the last n months, oldest first.
//
// The single most useful thing on the page. Month against month says
// whether this month is up; twelve months says whether the business is
// growing, and shows the seasonal shape — a driving school empties over
// Christmas every year, and an owner comparing December to November
// without that context concludes something is wrong.
func Trend(db *store.DB, tenantID, today string, n int) ([]MonthPoint, error) {
	out := make([]MonthPoint, 0, n)
	thisMonth := today[:7]

	for i := n - 1; i >= 0; i-- {
		m := addMonths(thisMonth, -i)
		start := m + "-01"
		end := addMonths(m, 1) + "-01"

		var p MonthPoint
		t, _ := time.Parse("2006-01", m)
		p.Label = t.Format("Jan")
		p.Year = t.Format("2006")
		p.Partial = m == thisMonth

		lessons, err := count(db, tenantID, taughtWhere, start, end)
		if err != nil {
			return nil, err
		}
		money, err := sum(db, tenantID, taughtWhere, start, end)
		if err != nil {
			return nil, err
		}
		p.Lessons, p.Money = int(lessons), money
		out = append(out, p)
	}
	return out, nil
}

const taughtWhere = `status IN ('completed', 'no_show')`

// Retention is whether people come back.
//
// A driving school lives on it: a learner needs twenty-odd lessons, so
// one who does not return after the first has not just cost one booking
// but the whole course. It is the number that says whether the teaching
// is working, and no amount of advertising fixes a bad figure here.
type Retention struct {
	// Of the people who took a first lesson in the window, how many
	// took a second — ever, not necessarily in the same month.
	FirstTimers int
	CameBack    int
	// Across everybody with a lesson in the window.
	AverageLessons float64
	// Learners with a lesson in the last 90 days.
	Active int
	// Had lessons before, nothing in 60 days, nothing booked. The
	// list worth a phone call.
	GoneQuiet int
}

func (r Retention) ReturnRate() float64 {
	if r.FirstTimers == 0 {
		return 0
	}
	return float64(r.CameBack) / float64(r.FirstTimers) * 100
}

func retention(db *store.DB, tenantID, start, next, today string) (Retention, error) {
	var r Retention

	// First-timers: whose earliest lesson falls in the month.
	err := db.QueryRow(`
		SELECT COUNT(*) FROM (
			SELECT client_id, MIN(start_time) AS first
			FROM bookings WHERE tenant_id = ? AND status != 'cancelled'
			GROUP BY client_id
		) WHERE first >= ? AND first < ?`, tenantID, start, next).Scan(&r.FirstTimers)
	if err != nil {
		return r, err
	}

	// Of those, who has more than one. Counted over all time, because
	// a learner who comes back next month still came back.
	err = db.QueryRow(`
		SELECT COUNT(*) FROM (
			SELECT client_id, MIN(start_time) AS first, COUNT(*) AS n
			FROM bookings WHERE tenant_id = ? AND status != 'cancelled'
			GROUP BY client_id
		) WHERE first >= ? AND first < ? AND n > 1`,
		tenantID, start, next).Scan(&r.CameBack)
	if err != nil {
		return r, err
	}

	db.QueryRow(`
		SELECT COALESCE(AVG(n), 0) FROM (
			SELECT COUNT(*) AS n FROM bookings
			WHERE tenant_id = ? AND status != 'cancelled'
			GROUP BY client_id
		)`, tenantID).Scan(&r.AverageLessons)

	db.QueryRow(`
		SELECT COUNT(DISTINCT client_id) FROM bookings
		WHERE tenant_id = ? AND status != 'cancelled' AND start_time >= ?`,
		tenantID, addDaysStr(today, -90)).Scan(&r.Active)

	// Quiet: taught before, nothing recent, and nothing in the diary.
	db.QueryRow(`
		SELECT COUNT(*) FROM (
			SELECT client_id, MAX(start_time) AS last
			FROM bookings WHERE tenant_id = ? AND status != 'cancelled'
			GROUP BY client_id
		) WHERE last < ?`, tenantID, addDaysStr(today, -60)).Scan(&r.GoneQuiet)

	return r, nil
}

// CancelDetail is who called off what, and what it cost.
//
// The headline rate says there is a problem; this says whose. School
// cancellations are the school's own doing and refund the card, so a
// month heavy with them is an operational failure, not a customer one.
type CancelDetail struct {
	ByCustomer    int
	BySchool      int
	AverageNotice float64
	FeesCharged   float64
	Credited      float64
	// Cancellations inside the shortest notice window, which are the
	// ones the policy was written for.
	LateNotice int
}

func cancelDetail(db *store.DB, tenantID, start, next string, tightest float64) (CancelDetail, error) {
	var c CancelDetail
	rows, err := db.Query(`
		SELECT COALESCE(cx.cancelled_by, ''), COALESCE(cx.notice_hours, 0),
		       COALESCE(cx.fee_amount, 0), COALESCE(cx.credited_amount, 0)
		FROM cancellations cx
		JOIN bookings b ON b.id = cx.booking_id
		WHERE b.tenant_id = ? AND b.start_time >= ? AND b.start_time < ?`,
		tenantID, start, next)
	if err != nil {
		return c, err
	}
	defer rows.Close()

	var noticeTotal float64
	var n int
	for rows.Next() {
		var by string
		var notice, fee, credited float64
		if err := rows.Scan(&by, &notice, &fee, &credited); err != nil {
			return c, err
		}
		if by == "customer" {
			c.ByCustomer++
		} else {
			c.BySchool++
		}
		noticeTotal += notice
		n++
		c.FeesCharged += fee
		c.Credited += credited
		if tightest > 0 && notice < tightest {
			c.LateNotice++
		}
	}
	if n > 0 {
		c.AverageNotice = noticeTotal / float64(n)
	}
	return c, rows.Err()
}

// Owed is money the school is holding that is not yet earned.
//
// Account credit is a liability: it was paid for, and it buys lessons
// that still have to be taught. An owner reading the bank balance as
// profit is reading somebody else's prepaid lessons as their own money.
type Owed struct {
	CreditOutstanding float64
	UnpaidBalances    float64
	UnpaidCount       int
}

func owed(db *store.DB, tenantID string) (Owed, error) {
	var o Owed

	// A ledger: credits positive, spends negative, so the balance is
	// the plain sum. Negative totals clamp to zero rather than reading
	// as the school being owed money.
	db.QueryRow(`
		SELECT COALESCE(SUM(amount), 0) FROM account_credits WHERE tenant_id = ?`,
		tenantID).Scan(&o.CreditOutstanding)
	if o.CreditOutstanding < 0 {
		o.CreditOutstanding = 0
	}

	// Quoted work priced above its deposit and not yet settled.
	db.QueryRow(`
		SELECT COALESCE(SUM(quoted_amount - price), 0), COUNT(*)
		FROM bookings
		WHERE tenant_id = ? AND quoted_amount > price AND balance_paid_at IS NULL`,
		tenantID).Scan(&o.UnpaidBalances, &o.UnpaidCount)

	return o, nil
}

// DemandSlot is one hour of the week and how often it sold.
type DemandSlot struct {
	Weekday string
	Hour    int
	Lessons int
}

// Demand is when people actually book, over the last twelve weeks.
//
// What it answers: whether to open more hours, and which. A school
// turning people away at 4pm on a Tuesday while Monday mornings sit
// empty does not need another instructor, it needs a different working
// week.
func demand(db *store.DB, tenantID, today string) ([]DemandSlot, error) {
	rows, err := db.Query(`
		SELECT strftime('%w', substr(start_time, 1, 10)) AS dow,
		       CAST(substr(start_time, 12, 2) AS INTEGER) AS hour,
		       COUNT(*)
		FROM bookings
		WHERE tenant_id = ? AND status != 'cancelled' AND start_time >= ?
		GROUP BY dow, hour
		ORDER BY dow, hour`, tenantID, addDaysStr(today, -84))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	names := map[string]string{"0": "Sun", "1": "Mon", "2": "Tue", "3": "Wed",
		"4": "Thu", "5": "Fri", "6": "Sat"}

	var out []DemandSlot
	for rows.Next() {
		var dow string
		var d DemandSlot
		if err := rows.Scan(&dow, &d.Hour, &d.Lessons); err != nil {
			return nil, err
		}
		d.Weekday = names[dow]
		out = append(out, d)
	}
	return out, rows.Err()
}

// LengthMix is which lesson length sells.
type LengthMix struct {
	Minutes int
	Lessons int
	Money   float64
}

func lengthMix(db *store.DB, tenantID, start, next string) ([]LengthMix, error) {
	rows, err := db.Query(`
		SELECT CAST(ROUND((julianday(end_time) - julianday(start_time)) * 1440) AS INTEGER) AS mins,
		       COUNT(*), COALESCE(SUM(price), 0)
		FROM bookings
		WHERE tenant_id = ? AND `+taughtWhere+`
		  AND start_time >= ? AND start_time < ?
		GROUP BY mins ORDER BY mins`, tenantID, start, next)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LengthMix
	for rows.Next() {
		var m LengthMix
		if err := rows.Scan(&m.Minutes, &m.Lessons, &m.Money); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// addDaysStr shifts a "2026-12-13" date string.
func addDaysStr(date string, n int) string {
	t, err := time.Parse("2006-01-02", date[:10])
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

// Capacity is how full an instructor's week is.
//
// The figure an owner needs before deciding whether to advertise or to
// take somebody on. Lessons taught alone cannot tell the two apart: a
// quiet month with everybody at 95% means there are no hours left to
// sell and the answer is another instructor, while the same month at
// 40% means the hours exist and nobody is buying them.
type Capacity struct {
	AvailableHours float64
	TaughtHours    float64
}

func (c Capacity) Utilisation() float64 {
	if c.AvailableHours <= 0 {
		return 0
	}
	return c.TaughtHours / c.AvailableHours * 100
}

// Known reports whether a working week was ever set up. An instructor
// with no template has no capacity to be a percentage of, and showing
// them at 0% reads as idle when it means unconfigured.
func (c Capacity) Known() bool { return c.AvailableHours > 0 }

// capacityFor totals the hours an instructor was open for business
// between two dates, honouring the same five things the booking page
// does: the weekly window, the break, whole-day time off, part-day
// time off and one-off extra hours.
//
// Only bookings are left out, since they are what we divide by.
func capacityFor(db *store.DB, tenantID, instructorID, from, to string) (float64, error) {
	type window struct{ start, end, bStart, bEnd string }
	week := map[int][]window{}

	rows, err := db.Query(`
		SELECT day_of_week, start_time, end_time,
		       COALESCE(break_start, ''), COALESCE(break_end, '')
		FROM availability_templates
		WHERE tenant_id = ? AND instructor_id = ?`, tenantID, instructorID)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var d int
		var w window
		if err := rows.Scan(&d, &w.start, &w.end, &w.bStart, &w.bEnd); err != nil {
			rows.Close()
			return 0, err
		}
		week[d] = append(week[d], w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	// Time off, by date. An empty start means the whole day — the NULL
	// case CLAUDE.md warns about, and getting it wrong here would show
	// an instructor on leave as idle rather than unavailable.
	type block struct{ start, end string }
	off := map[string][]block{}
	rows, err = db.Query(`
		SELECT date, COALESCE(start_time, ''), COALESCE(end_time, '')
		FROM blocked_dates WHERE tenant_id = ? AND instructor_id = ?
		  AND date >= ? AND date < ?`, tenantID, instructorID, from, to)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var d string
		var b block
		if err := rows.Scan(&d, &b.start, &b.end); err != nil {
			rows.Close()
			return 0, err
		}
		off[d] = append(off[d], b)
	}
	rows.Close()

	var total float64

	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		return 0, err
	}
	end, err := time.Parse("2006-01-02", to)
	if err != nil {
		return 0, err
	}

	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		date := d.Format("2006-01-02")
		blocks := off[date]

		wholeDay := false
		for _, b := range blocks {
			if b.start == "" {
				wholeDay = true
			}
		}
		if wholeDay {
			continue
		}

		for _, w := range week[int(d.Weekday())] {
			h := hoursBetween(w.start, w.end)
			h -= hoursBetween(w.bStart, w.bEnd) // lunch is not for sale
			for _, b := range blocks {
				h -= overlapHours(w.start, w.end, b.start, b.end)
			}
			if h > 0 {
				total += h
			}
		}
	}

	// Extra hours opened on specific dates — the mirror image of time
	// off, and capacity just as much as the template is.
	var extra float64
	rows, err = db.Query(`
		SELECT start_time, end_time FROM extra_availability
		WHERE tenant_id = ? AND instructor_id = ? AND date >= ? AND date < ?`,
		tenantID, instructorID, from, to)
	if err != nil {
		return total, err
	}
	defer rows.Close()
	for rows.Next() {
		var s, e string
		if err := rows.Scan(&s, &e); err != nil {
			return total, err
		}
		extra += hoursBetween(s, e)
	}
	return total + extra, rows.Err()
}

// hoursBetween measures two "HH:MM" wall-clock times.
//
// Wall clock throughout, never time.Time: these are the school's own
// hours and "09:00 to 17:00 is eight hours" is a wall-clock question,
// the same reason the rest of the app stores naive strings.
func hoursBetween(start, end string) float64 {
	a, ok1 := minutesOf(start)
	b, ok2 := minutesOf(end)
	if !ok1 || !ok2 || b <= a {
		return 0
	}
	return float64(b-a) / 60
}

func overlapHours(aStart, aEnd, bStart, bEnd string) float64 {
	a1, ok1 := minutesOf(aStart)
	a2, ok2 := minutesOf(aEnd)
	b1, ok3 := minutesOf(bStart)
	b2, ok4 := minutesOf(bEnd)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return 0
	}
	lo, hi := a1, a2
	if b1 > lo {
		lo = b1
	}
	if b2 < hi {
		hi = b2
	}
	if hi <= lo {
		return 0
	}
	return float64(hi-lo) / 60
}

func minutesOf(hhmm string) (int, bool) {
	if len(hhmm) < 5 || hhmm[2] != ':' {
		return 0, false
	}
	h := int(hhmm[0]-'0')*10 + int(hhmm[1]-'0')
	m := int(hhmm[3]-'0')*10 + int(hhmm[4]-'0')
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}
