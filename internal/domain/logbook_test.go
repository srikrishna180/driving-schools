package domain

import "testing"

// Queensland: three logbook hours per instructor hour, capped at ten
// instructor hours, against a hundred needed overall.
var qld = LogbookRule{Multiplier: 3, MaxInstructorHours: 10, TotalRequired: 100}

func TestWhereALearnerStands(t *testing.T) {
	cases := []struct {
		name                           string
		minutes                        int
		taught, counted, logbook, left float64
		capped                         bool
	}{
		{"nothing yet", 0, 0, 0, 0, 10, false},
		{"one lesson", 60, 1, 1, 3, 9, false},
		{"a ninety minute lesson", 90, 1.5, 1.5, 4.5, 8.5, false},
		{"four hours in", 240, 4, 4, 12, 6, false},
		{"exactly at the cap", 600, 10, 10, 30, 0, true},
		// Past the cap the lessons still happened — showing someone fewer
		// hours than they sat through reads as a mistake — but they stop
		// earning the concession.
		{"past the cap", 900, 15, 10, 30, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := Logbook(qld, c.minutes)
			if p.TaughtHours != c.taught {
				t.Errorf("taught = %v, want %v", p.TaughtHours, c.taught)
			}
			if p.CountedHours != c.counted {
				t.Errorf("counted = %v, want %v", p.CountedHours, c.counted)
			}
			if p.LogbookHours != c.logbook {
				t.Errorf("logbook = %v, want %v", p.LogbookHours, c.logbook)
			}
			if p.RemainingHours != c.left {
				t.Errorf("remaining = %v, want %v", p.RemainingHours, c.left)
			}
			if p.CapReached != c.capped {
				t.Errorf("capReached = %v, want %v", p.CapReached, c.capped)
			}
		})
	}
}

// The concession can never be worth more than the cap allows, however
// many lessons are taken.
func TestTheConcessionIsCappedForever(t *testing.T) {
	for _, m := range []int{600, 1200, 60000} {
		if got := Logbook(qld, m).LogbookHours; got != 30 {
			t.Errorf("%d minutes earned %v logbook hours, want 30", m, got)
		}
	}
}

// A school that does not teach driving gets nothing at all, rather than
// a panel full of zeroes.
func TestASchoolWithoutTheConcessionTracksNothing(t *testing.T) {
	var none LogbookRule
	if !none.Off() {
		t.Error("a zero rule should be off")
	}
	if p := Logbook(none, 600); p != (LogbookProgress{}) {
		t.Errorf("a school with no rule reported progress: %+v", p)
	}
}

// No cap configured means every hour counts.
func TestWithoutACapEveryHourCounts(t *testing.T) {
	rule := LogbookRule{Multiplier: 3}
	p := Logbook(rule, 1200) // 20 hours
	if p.LogbookHours != 60 {
		t.Errorf("logbook = %v, want 60", p.LogbookHours)
	}
	if p.CapReached {
		t.Error("reported a cap that was never configured")
	}
}

// Minutes that do not divide into whole hours must not drift.
func TestAwkwardLengthsDoNotDrift(t *testing.T) {
	if got := Logbook(qld, 45).TaughtHours; got != 0.75 {
		t.Errorf("45 minutes = %v hours, want 0.75", got)
	}
	if got := Logbook(qld, 45).LogbookHours; got != 2.25 {
		t.Errorf("45 minutes earned %v logbook hours, want 2.25", got)
	}
	// Three 50-minute lessons: 2.5 hours, 7.5 logbook hours, not 7.4999.
	if got := Logbook(qld, 150).LogbookHours; got != 7.5 {
		t.Errorf("150 minutes earned %v, want 7.5", got)
	}
}
