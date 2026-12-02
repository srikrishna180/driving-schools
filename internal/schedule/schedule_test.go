package schedule

import (
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/testdb"

	"github.com/srikrishna180/driving-schools/internal/store"
)

func testDB(t *testing.T) (*store.DB, Actor) {
	t.Helper()
	path := testdb.Open(t)
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	var a Actor
	if err := db.QueryRow(
		"SELECT id, tenant_id, role FROM instructors LIMIT 1",
	).Scan(&a.InstructorID, &a.TenantID, &a.Role); err != nil {
		t.Skipf("no instructor: %v", err)
	}
	return db, a
}

func workingDay(dow int) DayInput {
	return DayInput{DayOfWeek: dow, Working: true,
		StartTime: "09:00", EndTime: "17:00", SlotMinutes: 60}
}

func TestSavingAWeekReplacesItWholesale(t *testing.T) {
	db, a := testDB(t)
	t.Cleanup(func() {
		db.Exec("DELETE FROM availability_templates WHERE instructor_id = ?", a.InstructorID)
	})

	saved, err := SaveWeek(db, a, a.InstructorID,
		[]DayInput{workingDay(1), workingDay(2), workingDay(3)})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved != 3 {
		t.Fatalf("saved %d days, want 3", saved)
	}

	// Saving fewer days must remove the others, not merge with them.
	saved, err = SaveWeek(db, a, a.InstructorID, []DayInput{workingDay(1)})
	if err != nil {
		t.Fatalf("second save: %v", err)
	}
	if saved != 1 {
		t.Fatalf("saved %d, want 1", saved)
	}

	var rows int
	db.QueryRow("SELECT count(*) FROM availability_templates WHERE instructor_id = ?",
		a.InstructorID).Scan(&rows)
	if rows != 1 {
		t.Fatalf("%d template rows survive, want 1", rows)
	}
}

func TestATypoOnOneDayLeavesNothingSaved(t *testing.T) {
	// Validated in full before anything is written: half a saved week is
	// worse than a rejected one, because it looks like it worked.
	db, a := testDB(t)
	t.Cleanup(func() {
		db.Exec("DELETE FROM availability_templates WHERE instructor_id = ?", a.InstructorID)
	})

	// What matters is that the table is UNCHANGED, not that it is empty.
	// A school being edited already has a week saved, and asserting zero
	// only passed while another test happened to have cleared the table
	// first — which made this pass or fail depending on run order.
	var before int
	db.QueryRow("SELECT count(*) FROM availability_templates WHERE instructor_id = ?",
		a.InstructorID).Scan(&before)

	good := workingDay(1)
	bad := workingDay(5)
	bad.EndTime = "08:00" // finishes before it starts

	if _, err := SaveWeek(db, a, a.InstructorID, []DayInput{good, bad}); err == nil {
		t.Fatal("an impossible day was accepted")
	}

	var after int
	db.QueryRow("SELECT count(*) FROM availability_templates WHERE instructor_id = ?",
		a.InstructorID).Scan(&after)
	if after != before {
		t.Fatalf("the week went from %d rows to %d despite the save being rejected",
			before, after)
	}
}

func TestABreakMustSitInsideTheWorkingHours(t *testing.T) {
	// A break outside them silently does nothing, which looks saved and is
	// not — the worst kind of bug to report.
	db, a := testDB(t)

	d := workingDay(1)
	d.WantsBreak, d.BreakStart, d.BreakEnd = true, "18:00", "19:00"

	_, err := SaveWeek(db, a, a.InstructorID, []DayInput{d})
	if err == nil {
		t.Fatal("a break outside working hours was accepted")
	}
	if !strings.Contains(err.Error(), "inside the working hours") {
		t.Errorf("unhelpful message: %v", err)
	}
}

func TestABreakMustEndAfterItStarts(t *testing.T) {
	db, a := testDB(t)
	d := workingDay(1)
	d.WantsBreak, d.BreakStart, d.BreakEnd = true, "13:00", "12:00"

	if _, err := SaveWeek(db, a, a.InstructorID, []DayInput{d}); err == nil {
		t.Fatal("a backwards break was accepted")
	}
}

func TestAnInstructorCannotEditSomebodyElsesWeek(t *testing.T) {
	db, a := testDB(t)
	instructor := Actor{InstructorID: a.InstructorID, TenantID: a.TenantID, Role: "instructor"}

	_, err := SaveWeek(db, instructor, "somebody-else", []DayInput{workingDay(1)})
	if err == nil {
		t.Fatal("an instructor edited another schedule")
	}
	if !strings.Contains(err.Error(), "your own") {
		t.Errorf("message was %q", err)
	}
}

func TestAnOwnerCanEditAnyoneInTheirSchool(t *testing.T) {
	db, a := testDB(t)
	if a.Role != "owner" {
		t.Skip("the seeded instructor is not an owner")
	}
	t.Cleanup(func() {
		db.Exec("DELETE FROM availability_templates WHERE instructor_id = ?", a.InstructorID)
	})
	if _, err := SaveWeek(db, a, a.InstructorID, []DayInput{workingDay(1)}); err != nil {
		t.Fatalf("an owner was refused: %v", err)
	}
}

func TestWholeDayTimeOffStoresNulls(t *testing.T) {
	// NULL start and end are what "the whole day" means. Storing 00:00 to
	// 23:59 instead would read as part-day time off everywhere else.
	db, a := testDB(t)
	t.Cleanup(func() {
		db.Exec("DELETE FROM blocked_dates WHERE instructor_id = ?", a.InstructorID)
	})

	dates, err := AddTimeOff(db, a, TimeOffInput{
		InstructorID: a.InstructorID, Date: "2097-03-02", AllDay: true, Reason: "sick",
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if len(dates) != 1 {
		t.Fatalf("covered %d dates, want 1", len(dates))
	}

	var start, end any
	db.QueryRow("SELECT start_time, end_time FROM blocked_dates WHERE date = ?",
		"2097-03-02").Scan(&start, &end)
	if start != nil || end != nil {
		t.Fatalf("whole-day time off stored %v..%v, want NULLs", start, end)
	}
}

func TestPartDayTimeOffKeepsItsHours(t *testing.T) {
	db, a := testDB(t)
	t.Cleanup(func() {
		db.Exec("DELETE FROM blocked_dates WHERE instructor_id = ?", a.InstructorID)
	})

	if _, err := AddTimeOff(db, a, TimeOffInput{
		InstructorID: a.InstructorID, Date: "2097-03-03",
		StartTime: "12:00", EndTime: "14:00",
	}); err != nil {
		t.Fatalf("add: %v", err)
	}

	var start, end string
	db.QueryRow("SELECT start_time, end_time FROM blocked_dates WHERE date = ?",
		"2097-03-03").Scan(&start, &end)
	if start != "12:00" || end != "14:00" {
		t.Fatalf("stored %s..%s", start, end)
	}
}

func TestARangeIsRemovedAsOneThing(t *testing.T) {
	// The user entered "Mon to Fri" and expects to remove the same thing,
	// not one day of five.
	db, a := testDB(t)
	t.Cleanup(func() {
		db.Exec("DELETE FROM blocked_dates WHERE instructor_id = ?", a.InstructorID)
	})

	dates, err := AddTimeOff(db, a, TimeOffInput{
		InstructorID: a.InstructorID,
		Date:         "2097-04-01", UntilDate: "2097-04-05", AllDay: true,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if len(dates) != 5 {
		t.Fatalf("covered %d dates, want 5", len(dates))
	}

	var id string
	db.QueryRow("SELECT id FROM blocked_dates WHERE date = '2097-04-03'").Scan(&id)
	if err := Remove(db, a, "blocked_dates", id); err != nil {
		t.Fatalf("remove: %v", err)
	}

	var left int
	db.QueryRow("SELECT count(*) FROM blocked_dates WHERE date BETWEEN ? AND ?",
		"2097-04-01", "2097-04-05").Scan(&left)
	if left != 0 {
		t.Fatalf("%d days of the range survive", left)
	}
}

func TestARangeCannotSpanDecades(t *testing.T) {
	// A mistyped year would otherwise try to write thousands of rows.
	if _, err := DatesInRange("2026-01-01", "2099-01-01"); err == nil {
		t.Fatal("a 73-year range was accepted")
	}
	if _, err := DatesInRange("2026-05-02", "2026-05-01"); err == nil {
		t.Fatal("a backwards range was accepted")
	}
	if got, err := DatesInRange("2026-05-01", "2026-05-03"); err != nil || len(got) != 3 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestRemoveOnlyTouchesKnownTables(t *testing.T) {
	// The table name reaches a query, so it must come from a fixed set and
	// never from a request.
	db, a := testDB(t)
	if err := Remove(db, a, "bookings", "anything"); err == nil {
		t.Fatal("an arbitrary table name was accepted")
	}
	if err := Remove(db, a, "user; DROP TABLE bookings", "x"); err == nil {
		t.Fatal("an injected table name was accepted")
	}
}

func TestExtraHoursOpenUpADayTheTemplateDoesNotCover(t *testing.T) {
	db, a := testDB(t)
	t.Cleanup(func() {
		db.Exec("DELETE FROM extra_availability WHERE instructor_id = ?", a.InstructorID)
	})

	dates, err := AddExtraHours(db, a, ExtraHoursInput{
		InstructorID: a.InstructorID, Date: "2097-05-05",
		StartTime: "18:00", EndTime: "20:00", SlotMinutes: 60,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if len(dates) != 1 {
		t.Fatalf("covered %d dates", len(dates))
	}
}
