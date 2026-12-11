package domain

import (
	"sort"
	"strings"
	"time"
)

// Availability — the five things that decide whether a slot is offered.
//
// A slot survives only if all five agree: it sits inside a working window,
// no confirmed booking overlaps it, no time off covers it, no break cuts
// through it, and — where the weekly template does not reach — one-off extra
// hours opened it up. Anything that lists slots has to honour all five, or
// the calendar offers times the confirm step then refuses.
//
// Everything here is pure: the caller loads rows once and these functions do
// the rest in memory. That is what makes the logic testable without a
// database and portable to any transport.

// Template is one weekday of someone's working week.
type Template struct {
	DayOfWeek   int
	StartTime   string // "09:00"
	EndTime     string // "17:00"
	SlotMinutes int
	// Empty means the day is worked straight through. A day carries at most
	// one break; that is how lunch is modelled.
	BreakStart string
	BreakEnd   string
}

// Extra is hours opened up on one specific date that the weekly template
// does not cover — the mirror image of time off.
type Extra struct {
	Date        string
	StartTime   string
	EndTime     string
	SlotMinutes int
}

// Span is a half-open range of stored date-times: it occupies StartTime up
// to, but not including, EndTime. Back-to-back bookings therefore do not
// overlap, which is the rule a booking diary needs.
type Span struct {
	StartTime string // "2026-08-27T09:00"
	EndTime   string
}

// PartialBlock is time off covering only part of a day. Whole-day time off
// lives in Availability.Blocked instead, because a NULL start and end in the
// database means the entire day is gone.
type PartialBlock struct {
	Date      string
	StartTime string // "12:00"
	EndTime   string
}

// Availability is everything needed to answer "what is free" for one person
// over a date range.
type Availability struct {
	Templates     []Template
	Blocked       map[string]bool
	PartialBlocks []PartialBlock
	Extras        []Extra
	Booked        []Span
	// Busy periods imported from the staff member's own calendar. These
	// block a slot exactly as a booking does — that is the point of
	// importing them.
	External []Span
}

// SlotOptions are the knobs that vary per deployment or per request.
type SlotOptions struct {
	Timezone string
	// Don't offer slots starting sooner than this many hours from now.
	MinimumNoticeHours float64
	Now                time.Time
	// Granularity of offered start times. Zero falls back to the template's
	// own slot size.
	StepMinutes int
	// Minutes to keep free either side of an existing booking, for getting
	// between jobs.
	BufferMinutes int
	// How far ahead bookings are accepted. Empty means no limit.
	LastBookableDate string
}

// window is a bookable stretch of one day, from either source.
type window struct {
	startTime, endTime   string
	slotMinutes          int
	breakStart, breakEnd string
}

// windowsFor collects the day's bookable stretches: the weekly template for
// that weekday, plus any one-off extra hours on that date. Templates alone
// are never the answer — extras are how a one-off Sunday or a late finish
// gets offered at all.
func (a Availability) windowsFor(date string) []window {
	dow := DayOfWeek(date)
	var out []window

	for _, t := range a.Templates {
		if t.DayOfWeek != dow {
			continue
		}
		out = append(out, window{t.StartTime, t.EndTime, t.SlotMinutes, t.BreakStart, t.BreakEnd})
	}
	for _, e := range a.Extras {
		if e.Date != date {
			continue
		}
		out = append(out, window{e.StartTime, e.EndTime, e.SlotMinutes, "", ""})
	}
	return out
}

// busyOn gathers everything that blocks a slot on a date: confirmed
// bookings (grown by the travel buffer), part-day time off, breaks, and
// imported calendar events.
//
// The buffer grows existing bookings at both ends rather than shrinking the
// working window. Nobody is travelling from anywhere at 9am, so a buffer
// must never push the first slot later or drop the last one.
func (a Availability) busyOn(date string, windows []window, bufferMinutes int) []Span {
	var busy []Span

	for _, b := range a.Booked {
		if !strings.HasPrefix(b.StartTime, date) && !strings.HasPrefix(b.EndTime, date) {
			continue
		}
		if bufferMinutes > 0 {
			busy = append(busy, Span{
				StartTime: AddMinutes(b.StartTime, -bufferMinutes),
				EndTime:   AddMinutes(b.EndTime, bufferMinutes),
			})
			continue
		}
		busy = append(busy, b)
	}

	// Part-day time off blocks a range exactly like a booking does.
	for _, p := range a.PartialBlocks {
		if p.Date == date {
			busy = append(busy, Span{date + "T" + p.StartTime, date + "T" + p.EndTime})
		}
	}

	for _, w := range windows {
		if w.breakStart != "" && w.breakEnd != "" {
			busy = append(busy, Span{date + "T" + w.breakStart, date + "T" + w.breakEnd})
		}
	}

	// An imported event can span days, so compare both ends against the date
	// rather than requiring it to start on one.
	for _, e := range a.External {
		if e.StartTime[:len("2006-01-02")] <= date && e.EndTime[:len("2006-01-02")] >= date {
			busy = append(busy, e)
		}
	}

	return busy
}

// overlaps reports whether two half-open spans collide. Touching ends do not:
// 09:15-09:45 followed by 09:45-10:15 is two lessons, not a clash.
func overlaps(aStart, aEnd, bStart, bEnd string) bool {
	return aStart < bEnd && aEnd > bStart
}

// StartTimesFor lists the times a booking of durationMinutes could start on
// a date, as "HH:MM", in order.
func StartTimesFor(a Availability, date string, durationMinutes int, opt SlotOptions) []string {
	if a.Blocked[date] {
		return nil
	}
	if opt.LastBookableDate != "" && date > opt.LastBookableDate {
		return nil
	}

	windows := a.windowsFor(date)
	if len(windows) == 0 {
		return nil
	}

	busy := a.busyOn(date, windows, opt.BufferMinutes)
	earliest := opt.Now.Add(time.Duration(opt.MinimumNoticeHours * float64(time.Hour)))

	seen := map[string]bool{}
	var times []string

	for _, w := range windows {
		// Step by the configured granularity, not the template's slot size:
		// a 90 minute lesson on a 60 minute grid can only start on the hour,
		// so a 9-5 day never offers 15:30 even though it ends exactly at
		// 17:00.
		step := opt.StepMinutes
		if step <= 0 {
			step = w.slotMinutes
		}
		if step <= 0 {
			continue
		}

		windowStart, windowEnd := TimeToMinutes(w.startTime), TimeToMinutes(w.endTime)

		for m := windowStart; m+durationMinutes <= windowEnd; m += step {
			clock := MinutesToTime(m)
			if seen[clock] {
				continue
			}

			start := date + "T" + clock
			end := date + "T" + MinutesToTime(m+durationMinutes)

			blocked := false
			for _, b := range busy {
				if overlaps(start, end, b.StartTime, b.EndTime) {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}

			if ToInstant(start, opt.Timezone).Before(earliest) {
				continue
			}

			seen[clock] = true
			times = append(times, clock)
		}
	}

	sort.Strings(times)
	return times
}

// RunLength is how many minutes are free from a given start, which is what
// decides the longest booking that could begin there.
//
// Used both by the public calendar and by cover-for-leave, so a colleague is
// only offered a lesson they could actually take.
func RunLength(a Availability, slotStart string, opt SlotOptions) int {
	date, clock, ok := strings.Cut(slotStart, "T")
	if !ok || a.Blocked[date] {
		return 0
	}

	windows := a.windowsFor(date)
	startMin := TimeToMinutes(clock)

	// The run lives inside whichever window contains this start.
	var win *window
	for i := range windows {
		if startMin >= TimeToMinutes(windows[i].startTime) && startMin < TimeToMinutes(windows[i].endTime) {
			win = &windows[i]
			break
		}
	}
	if win == nil {
		return 0
	}

	busy := a.busyOn(date, windows, opt.BufferMinutes)

	// Starting inside anything closed leaves no room at all.
	for _, b := range busy {
		if slotStart >= b.StartTime && slotStart < b.EndTime {
			return 0
		}
	}

	// The run ends at whichever comes first: the end of the working window,
	// or the start of the next thing in the way.
	boundary := TimeToMinutes(win.endTime)
	for _, b := range busy {
		if !strings.HasPrefix(b.StartTime, date) {
			continue
		}
		if bStart := TimeToMinutes(b.StartTime[len(date)+1:]); bStart > startMin && bStart < boundary {
			boundary = bStart
		}
	}

	if boundary < startMin {
		return 0
	}
	return boundary - startMin
}

// CalendarDay is one cell of the booking calendar.
type CalendarDay struct {
	Date       string
	DayOfMonth int
	InMonth    bool
	Available  bool
	// IsToday marks the cell the viewer would call today, in the school's
	// timezone rather than the server's or the browser's. A calendar that
	// highlights the wrong day is worse than one that highlights none.
	IsToday bool
}

// BuildMonthGrid lays a month out as whole weeks, Monday first, flagging
// which days have anything bookable. monthStart is any date in the month.
func BuildMonthGrid(a Availability, monthStart string, durationMinutes int, opt SlotOptions) []CalendarDay {
	first := monthStart[:8] + "01"
	month := monthStart[:7]

	// Monday-first: shift Sunday (0) to the end of the week.
	lead := (DayOfWeek(first) + 6) % 7
	cursor := AddDays(first, -lead)

	today := TodayIn(opt.Timezone, opt.Now)

	var days []CalendarDay
	for len(days) < 42 {
		days = append(days, CalendarDay{
			Date:       cursor,
			DayOfMonth: dayOfMonth(cursor),
			InMonth:    strings.HasPrefix(cursor, month),
			Available:  len(StartTimesFor(a, cursor, durationMinutes, opt)) > 0,
			IsToday:    cursor == today,
		})
		cursor = AddDays(cursor, 1)

		// Stop at the end of the week that contains the end of the month.
		if len(days)%7 == 0 && !strings.HasPrefix(cursor, month) && len(days) >= 28 {
			break
		}
	}
	return days
}

func dayOfMonth(date string) int {
	t, err := time.Parse(layoutDate, date)
	if err != nil {
		return 0
	}
	return t.Day()
}
