package booking

import (
	"testing"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Capacity has to honour the same five things the booking page does.
// Getting it wrong does not produce an obvious error — it produces a
// plausible percentage that sends the owner to hire somebody they do
// not need.
func TestCapacityCountsTheWorkingWeek(t *testing.T) {
	db, tenantID, _, _ := testDB(t)
	id := freshInstructor(t, db, tenantID)

	// Mon–Fri, 9 to 5.
	for d := 1; d <= 5; d++ {
		mustExec(t, db, `INSERT INTO availability_templates
			(id, tenant_id, instructor_id, day_of_week, start_time, end_time, slot_minutes)
			VALUES (?, ?, ?, ?, '09:00', '17:00', 60)`,
			domain.NewID(), tenantID, id, d)
	}

	// Mon 2 Mar to Sun 8 Mar 2026: five working days of eight hours.
	got, err := capacityFor(db, tenantID, id, "2026-03-02", "2026-03-09")
	if err != nil {
		t.Fatalf("capacity: %v", err)
	}
	if got != 40 {
		t.Errorf("a 9–5 week came to %v hours, want 40", got)
	}
}

// Lunch is not for sale, so it is not capacity either.
func TestABreakIsNotCapacity(t *testing.T) {
	db, tenantID, _, _ := testDB(t)
	id := freshInstructor(t, db, tenantID)

	mustExec(t, db, `INSERT INTO availability_templates
		(id, tenant_id, instructor_id, day_of_week, start_time, end_time,
		 slot_minutes, break_start, break_end)
		VALUES (?, ?, ?, 1, '09:00', '17:00', 60, '12:00', '13:00')`,
		domain.NewID(), tenantID, id)

	got, err := capacityFor(db, tenantID, id, "2026-03-02", "2026-03-03")
	if err != nil {
		t.Fatalf("capacity: %v", err)
	}
	if got != 7 {
		t.Errorf("8 hours less an hour's lunch came to %v, want 7", got)
	}
}

// NULL start and end mean the whole day is off. Anything reading
// blocked_dates has to handle that, or a dentist appointment and three
// weeks' leave look the same.
func TestWholeDayTimeOffRemovesTheWholeDay(t *testing.T) {
	db, tenantID, _, _ := testDB(t)
	id := freshInstructor(t, db, tenantID)

	mustExec(t, db, `INSERT INTO availability_templates
		(id, tenant_id, instructor_id, day_of_week, start_time, end_time, slot_minutes)
		VALUES (?, ?, ?, 1, '09:00', '17:00', 60)`, domain.NewID(), tenantID, id)
	mustExec(t, db, `INSERT INTO blocked_dates
		(id, tenant_id, instructor_id, date, start_time, end_time)
		VALUES (?, ?, ?, '2026-03-02', NULL, NULL)`, domain.NewID(), tenantID, id)

	got, err := capacityFor(db, tenantID, id, "2026-03-02", "2026-03-03")
	if err != nil {
		t.Fatalf("capacity: %v", err)
	}
	if got != 0 {
		t.Errorf("a day fully off still counted %v hours", got)
	}
}

// Part-day time off takes its own hours and no more.
func TestPartDayTimeOffTakesOnlyItsOwnHours(t *testing.T) {
	db, tenantID, _, _ := testDB(t)
	id := freshInstructor(t, db, tenantID)

	mustExec(t, db, `INSERT INTO availability_templates
		(id, tenant_id, instructor_id, day_of_week, start_time, end_time, slot_minutes)
		VALUES (?, ?, ?, 1, '09:00', '17:00', 60)`, domain.NewID(), tenantID, id)
	mustExec(t, db, `INSERT INTO blocked_dates
		(id, tenant_id, instructor_id, date, start_time, end_time)
		VALUES (?, ?, ?, '2026-03-02', '14:00', '16:00')`, domain.NewID(), tenantID, id)

	got, err := capacityFor(db, tenantID, id, "2026-03-02", "2026-03-03")
	if err != nil {
		t.Fatalf("capacity: %v", err)
	}
	if got != 6 {
		t.Errorf("8 hours less a 2-hour appointment came to %v, want 6", got)
	}
}

// Extra hours are the mirror image of time off, and capacity just as
// much as the template is.
func TestExtraHoursAddCapacity(t *testing.T) {
	db, tenantID, _, _ := testDB(t)
	id := freshInstructor(t, db, tenantID)

	// A Saturday, which the template does not cover.
	mustExec(t, db, `INSERT INTO extra_availability
		(id, tenant_id, instructor_id, date, start_time, end_time, slot_minutes)
		VALUES (?, ?, ?, '2026-03-07', '10:00', '14:00', 60)`,
		domain.NewID(), tenantID, id)

	got, err := capacityFor(db, tenantID, id, "2026-03-02", "2026-03-09")
	if err != nil {
		t.Fatalf("capacity: %v", err)
	}
	if got != 4 {
		t.Errorf("a one-off Saturday came to %v hours, want 4", got)
	}
}

// An instructor with no working week has nothing to be a percentage
// of. Reporting 0% would read as idle when it means unconfigured.
func TestNoWorkingWeekIsUnknownRatherThanZero(t *testing.T) {
	c := Capacity{AvailableHours: 0, TaughtHours: 0}
	if c.Known() {
		t.Error("an instructor with no template claimed a known capacity")
	}
	if c.Utilisation() != 0 {
		t.Errorf("utilisation divided by zero and got %v", c.Utilisation())
	}
}

// freshInstructor adds a staff row with no availability of its own, so
// each test builds exactly the working week it is testing rather than
// inheriting whatever the seed data happens to hold.
func freshInstructor(t *testing.T, db *store.DB, tenantID string) string {
	t.Helper()
	id := domain.NewID()
	userID := domain.NewID()
	mustExec(t, db, `INSERT INTO user (id, name, email, email_verified, created_at, updated_at)
		VALUES (?, 'Capacity Test', ?, 0, datetime('now'), datetime('now'))`,
		userID, userID+"@test.invalid")
	mustExec(t, db, `INSERT INTO instructors
		(id, tenant_id, name, email, role, user_id, hourly_rate, takes_bookings)
		VALUES (?, ?, 'Capacity Test', ?, 'instructor', ?, 70, 1)`,
		id, tenantID, userID+"@test.invalid", userID)

	t.Cleanup(func() {
		db.Exec("DELETE FROM availability_templates WHERE instructor_id = ?", id)
		db.Exec("DELETE FROM blocked_dates WHERE instructor_id = ?", id)
		db.Exec("DELETE FROM extra_availability WHERE instructor_id = ?", id)
		db.Exec("DELETE FROM instructors WHERE id = ?", id)
		db.Exec("DELETE FROM user WHERE id = ?", userID)
	})
	return id
}

func mustExec(t *testing.T, db *store.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("exec: %v", err)
	}
}

// An instructor who taught nothing still has open hours. Counting only
// the ones with bookings would divide by a smaller denominator every
// quiet month, so an empty diary could report as a full one — the
// opposite of what the figure is for.
func TestAnIdleInstructorStillCountsAsCapacity(t *testing.T) {
	db, tenantID, _, _ := testDB(t)
	id := freshInstructor(t, db, tenantID)
	for d := 1; d <= 5; d++ {
		mustExec(t, db, `INSERT INTO availability_templates
			(id, tenant_id, instructor_id, day_of_week, start_time, end_time, slot_minutes)
			VALUES (?, ?, ?, ?, '09:00', '17:00', 60)`,
			domain.NewID(), tenantID, id, d)
	}

	in, err := MonthTo(db, tenantID, "2026-03-15")
	if err != nil {
		t.Fatalf("insights: %v", err)
	}

	var found bool
	for _, i := range in.Instructors {
		if i.ID == id {
			found = true
			if i.Lessons != 0 {
				t.Errorf("a fresh instructor had %d lessons", i.Lessons)
			}
			if !i.Known() {
				t.Error("their working week was not counted as capacity")
			}
		}
	}
	if !found {
		t.Fatal("an instructor with no lessons was left out of the figures entirely")
	}
	if in.Capacity.AvailableHours <= 0 {
		t.Error("the school's capacity ignored an idle instructor")
	}
}
