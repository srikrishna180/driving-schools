package domain

import (
	"strings"
	"testing"
	"time"
)

// A Thursday, comfortably in the future so minimum notice never interferes.
const thursday = "2026-08-27"

func baseOpts() SlotOptions {
	return SlotOptions{
		Timezone: DefaultTimezone,
		Now:      time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
	}
}

func nineToFive() Availability {
	return Availability{
		Templates: []Template{{DayOfWeek: 4, StartTime: "09:00", EndTime: "17:00", SlotMinutes: 60}},
		Blocked:   map[string]bool{},
	}
}

func joined(times []string) string { return strings.Join(times, ",") }

func TestOffersTheWholeWorkingDay(t *testing.T) {
	got := StartTimesFor(nineToFive(), thursday, 60, baseOpts())
	want := "09:00,10:00,11:00,12:00,13:00,14:00,15:00,16:00"
	if joined(got) != want {
		t.Fatalf("got %s", joined(got))
	}
}

func TestOffersNothingOnADayNotWorked(t *testing.T) {
	// Saturday: no template for that weekday.
	if got := StartTimesFor(nineToFive(), "2026-08-29", 60, baseOpts()); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestALongerBookingMustFitBeforeClosing(t *testing.T) {
	// 16:00 + 120 would run to 18:00, past a 17:00 finish.
	got := StartTimesFor(nineToFive(), thursday, 120, baseOpts())
	if last := got[len(got)-1]; last != "15:00" {
		t.Fatalf("last start = %s, want 15:00", last)
	}
}

func TestStepDecouplesFromTheTemplateSlotSize(t *testing.T) {
	// The reason stepMinutes exists: on a 60 minute grid a 90 minute lesson
	// can only start on the hour, so a 9-5 day never offers 15:30 even
	// though it would finish exactly at 17:00.
	opt := baseOpts()
	opt.StepMinutes = 30
	got := StartTimesFor(nineToFive(), thursday, 90, opt)
	if last := got[len(got)-1]; last != "15:30" {
		t.Fatalf("last start = %s, want 15:30", last)
	}
}

func TestAConfirmedBookingBlocksItsSlot(t *testing.T) {
	a := nineToFive()
	a.Booked = []Span{{thursday + "T11:00", thursday + "T12:00"}}
	got := joined(StartTimesFor(a, thursday, 60, baseOpts()))
	if strings.Contains(got, "11:00") {
		t.Fatalf("11:00 was offered over a booking: %s", got)
	}
	if !strings.Contains(got, "12:00") {
		t.Fatalf("12:00 should still be free: %s", got)
	}
}

func TestBackToBackBookingsDoNotOverlap(t *testing.T) {
	// 09:15-09:45 then 09:45-10:15 is two lessons, not a clash. The TS suite
	// got this wrong repeatedly, so it is pinned here.
	a := nineToFive()
	a.Templates[0].SlotMinutes = 15
	a.Booked = []Span{{thursday + "T09:15", thursday + "T09:45"}}
	opt := baseOpts()
	opt.StepMinutes = 15
	if !strings.Contains(joined(StartTimesFor(a, thursday, 30, opt)), "09:45") {
		t.Fatal("09:45 must be offered immediately after a booking ending then")
	}
}

func TestWholeDayTimeOffRemovesEverything(t *testing.T) {
	a := nineToFive()
	a.Blocked[thursday] = true
	if got := StartTimesFor(a, thursday, 60, baseOpts()); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestPartDayTimeOffOnlyRemovesThoseHours(t *testing.T) {
	a := nineToFive()
	a.PartialBlocks = []PartialBlock{{thursday, "12:00", "14:00"}}
	got := joined(StartTimesFor(a, thursday, 60, baseOpts()))
	for _, gone := range []string{"12:00", "13:00"} {
		if strings.Contains(got, gone) {
			t.Errorf("%s should be off: %s", gone, got)
		}
	}
	if !strings.Contains(got, "14:00") || !strings.Contains(got, "09:00") {
		t.Errorf("the rest of the day should stand: %s", got)
	}
}

func TestABreakClosesTheMiddleOfTheDay(t *testing.T) {
	a := nineToFive()
	a.Templates[0].BreakStart, a.Templates[0].BreakEnd = "12:00", "13:00"
	got := joined(StartTimesFor(a, thursday, 60, baseOpts()))
	if strings.Contains(got, "12:00") {
		t.Fatalf("lunch was offered: %s", got)
	}
	if !strings.Contains(got, "13:00") {
		t.Fatalf("13:00 should be free: %s", got)
	}
}

func TestExtraHoursOpenUpADayTheTemplateDoesNotCover(t *testing.T) {
	// A one-off Sunday. Templates alone would offer nothing.
	a := nineToFive()
	sunday := "2026-08-30"
	a.Extras = []Extra{{Date: sunday, StartTime: "10:00", EndTime: "12:00", SlotMinutes: 60}}
	got := joined(StartTimesFor(a, sunday, 60, baseOpts()))
	if got != "10:00,11:00" {
		t.Fatalf("got %s", got)
	}
}

func TestTimeOffBeatsExtraHours(t *testing.T) {
	a := nineToFive()
	a.Extras = []Extra{{Date: thursday, StartTime: "18:00", EndTime: "20:00", SlotMinutes: 60}}
	a.Blocked[thursday] = true
	if got := StartTimesFor(a, thursday, 60, baseOpts()); len(got) != 0 {
		t.Fatalf("time off must win over extra hours, got %v", got)
	}
}

func TestAnImportedCalendarEventBlocksASlot(t *testing.T) {
	a := nineToFive()
	a.External = []Span{{thursday + "T10:00", thursday + "T11:00"}}
	if strings.Contains(joined(StartTimesFor(a, thursday, 60, baseOpts())), "10:00") {
		t.Fatal("an imported busy period must block the slot")
	}
}

func TestMinimumNoticeHidesSlotsTooSoon(t *testing.T) {
	opt := baseOpts()
	// 08:00 Brisbane on the day itself, with two hours' notice required.
	opt.Now = ToInstant(thursday+"T08:00", DefaultTimezone)
	opt.MinimumNoticeHours = 2
	got := joined(StartTimesFor(nineToFive(), thursday, 60, opt))
	if strings.Contains(got, "09:00") {
		t.Errorf("09:00 is inside the notice window: %s", got)
	}
	if !strings.Contains(got, "10:00") {
		t.Errorf("10:00 is exactly at the boundary and should stand: %s", got)
	}
}

func TestBufferGrowsBookingsButNeverShrinksTheDay(t *testing.T) {
	// The rule that matters: nobody is travelling from anywhere at 9am, so a
	// buffer must not push the first slot later or drop the last one.
	a := nineToFive()
	opt := baseOpts()
	opt.BufferMinutes = 30

	got := joined(StartTimesFor(a, thursday, 60, opt))
	if !strings.HasPrefix(got, "09:00") {
		t.Errorf("first slot moved: %s", got)
	}
	if !strings.HasSuffix(got, "16:00") {
		t.Errorf("last slot dropped: %s", got)
	}
}

func TestBufferKeepsTimeFreeEitherSideOfABooking(t *testing.T) {
	a := nineToFive()
	a.Booked = []Span{{thursday + "T12:00", thursday + "T13:00"}}
	opt := baseOpts()
	opt.BufferMinutes = 30

	got := joined(StartTimesFor(a, thursday, 60, opt))
	// 11:00-12:00 would finish exactly as the booking starts, leaving no
	// travel time; 13:00 would start the moment it ends.
	for _, gone := range []string{"11:00", "12:00", "13:00"} {
		if strings.Contains(got, gone) {
			t.Errorf("%s should be blocked by the buffer: %s", gone, got)
		}
	}
	if !strings.Contains(got, "10:00") || !strings.Contains(got, "14:00") {
		t.Errorf("slots clear of the buffer should stand: %s", got)
	}
}

func TestBookingWindowStopsAtTheLastBookableDate(t *testing.T) {
	opt := baseOpts()
	opt.LastBookableDate = "2026-08-20"
	if got := StartTimesFor(nineToFive(), thursday, 60, opt); len(got) != 0 {
		t.Fatalf("got %v beyond the booking window", got)
	}
}

func TestRunLengthStopsAtTheNextBooking(t *testing.T) {
	a := nineToFive()
	a.Booked = []Span{{thursday + "T11:00", thursday + "T12:00"}}
	if got := RunLength(a, thursday+"T09:00", baseOpts()); got != 120 {
		t.Fatalf("got %d minutes, want 120", got)
	}
}

func TestRunLengthStopsAtTheEndOfTheDay(t *testing.T) {
	if got := RunLength(nineToFive(), thursday+"T16:00", baseOpts()); got != 60 {
		t.Fatalf("got %d, want 60", got)
	}
}

func TestRunLengthStopsAtABreak(t *testing.T) {
	a := nineToFive()
	a.Templates[0].BreakStart, a.Templates[0].BreakEnd = "12:00", "13:00"
	if got := RunLength(a, thursday+"T10:00", baseOpts()); got != 120 {
		t.Fatalf("got %d, want 120", got)
	}
}

func TestRunLengthIsZeroInsideSomethingClosed(t *testing.T) {
	a := nineToFive()
	a.PartialBlocks = []PartialBlock{{thursday, "12:00", "14:00"}}
	if got := RunLength(a, thursday+"T12:30", baseOpts()); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
}

func TestRunLengthIsZeroOutsideTheWorkingDay(t *testing.T) {
	if got := RunLength(nineToFive(), thursday+"T18:00", baseOpts()); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
}

func TestMonthGridFlagsBookableDays(t *testing.T) {
	grid := BuildMonthGrid(nineToFive(), "2026-08-01", 60, baseOpts())
	if len(grid)%7 != 0 {
		t.Fatalf("grid is %d cells, not whole weeks", len(grid))
	}

	var weekdayAvailable, weekendAvailable int
	for _, d := range grid {
		if !d.InMonth || !d.Available {
			continue
		}
		if DayOfWeek(d.Date) == 4 {
			weekdayAvailable++
		} else {
			weekendAvailable++
		}
	}
	if weekdayAvailable == 0 {
		t.Error("Thursdays should be bookable")
	}
	if weekendAvailable != 0 {
		t.Error("only Thursdays have a template")
	}
}

func TestMonthGridStartsOnMonday(t *testing.T) {
	grid := BuildMonthGrid(nineToFive(), "2026-08-01", 60, baseOpts())
	if DayOfWeek(grid[0].Date) != 1 {
		t.Fatalf("grid starts on weekday %d, want Monday (1)", DayOfWeek(grid[0].Date))
	}
}
