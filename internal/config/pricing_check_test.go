package config

import "testing"

func school() School {
	return School{Services: []Service{
		{Name: "1 hour", Minutes: 60},
		{Name: "1.5 hour", Minutes: 90},
		{Name: "2 hour", Minutes: 120, Price: 130},
	}}
}

// The case that actually happened: the rate went up, the fixed
// two-hour price did not, and the booking page quietly offered more
// driving for less money.
func TestARateThatOvertakesAFixedPriceIsReported(t *testing.T) {
	got := school().PriceAnomalies([]Instructor{{Name: "Priya", Rate: 90}})
	if len(got) == 0 {
		t.Fatal("a 1.5-hour lesson at $135 against a 2-hour at $130 was not reported")
	}
	a := got[0]
	if a.Shorter != "1.5 hour" || a.Longer != "2 hour" {
		t.Errorf("reported the wrong pair: %s then %s", a.Shorter, a.Longer)
	}
	if a.ShorterPrice != 135 || a.LongerPrice != 130 {
		t.Errorf("prices = %v and %v, want 135 and 130", a.ShorterPrice, a.LongerPrice)
	}
	if a.Instructor != "Priya" {
		t.Errorf("instructor = %q", a.Instructor)
	}
}

// The ordinary case must stay quiet, or the warning becomes wallpaper.
func TestSanePricingIsNotReported(t *testing.T) {
	if got := school().PriceAnomalies([]Instructor{{Name: "Priya", Rate: 70}}); len(got) != 0 {
		t.Errorf("a sensible $70 rate was reported as a problem: %+v", got)
	}
}

// Two lengths at one price is not a discount, it is a mistake that
// reads as one.
func TestAnEqualPriceCountsAsAnAnomaly(t *testing.T) {
	s := School{Services: []Service{
		{Name: "1 hour", Minutes: 60, Price: 100},
		{Name: "2 hour", Minutes: 120, Price: 100},
	}}
	if got := s.PriceAnomalies([]Instructor{{Name: "X", Rate: 70}}); len(got) != 1 {
		t.Errorf("two lengths at the same price gave %d warnings, want 1", len(got))
	}
}

// Each instructor is priced on their own rate, so one person's mistake
// is not reported against everybody.
func TestOnlyTheInstructorWhoseRateCausesItIsNamed(t *testing.T) {
	got := school().PriceAnomalies([]Instructor{
		{Name: "Fine", Rate: 70},
		{Name: "Broken", Rate: 95},
	})
	if len(got) != 1 {
		t.Fatalf("want exactly one warning, got %d: %+v", len(got), got)
	}
	if got[0].Instructor != "Broken" {
		t.Errorf("named %q, want Broken", got[0].Instructor)
	}
}

// An instructor with no rate yet prices nothing, and must not produce a
// warning about $0 lessons.
func TestAnInstructorWithNoRateIsSkipped(t *testing.T) {
	if got := school().PriceAnomalies([]Instructor{{Name: "New", Rate: 0}}); len(got) != 0 {
		t.Errorf("an unset rate produced warnings: %+v", got)
	}
}

// Services are not guaranteed to arrive shortest-first.
func TestOrderOfServicesDoesNotMatter(t *testing.T) {
	s := School{Services: []Service{
		{Name: "2 hour", Minutes: 120, Price: 130},
		{Name: "1 hour", Minutes: 60},
		{Name: "1.5 hour", Minutes: 90},
	}}
	got := s.PriceAnomalies([]Instructor{{Name: "Priya", Rate: 90}})
	if len(got) != 1 || got[0].Shorter != "1.5 hour" {
		t.Errorf("out-of-order services gave %+v", got)
	}
}
