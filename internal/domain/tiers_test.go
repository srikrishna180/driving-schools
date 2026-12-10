package domain

import (
	"strings"
	"testing"
)

// The published terms, as written:
//
//	less than 12 hours  -> forfeit the full booking fee
//	less than 18 hours  -> forfeit 50%
//	less than 24 hours  -> forfeit 10%
//
// The software charged 100% at every one of these, so a customer cancelling
// a $70 lesson 20 hours ahead was promised a $7 fee and charged $70. These
// tests are the terms, so the two cannot drift apart again.
var published = CancellationPolicy{
	Tiers: []FeeTier{
		{WithinHours: 12, FeeType: FeePercent, FeeValue: 100},
		{WithinHours: 18, FeeType: FeePercent, FeeValue: 50},
		{WithinHours: 24, FeeType: FeePercent, FeeValue: 10},
	},
	NoShowFeeType:                 FeePercent,
	NoShowFeeValue:                100,
	InstructorCancelRefundPercent: 100,
}

func TestTheFeeMatchesTheTermsAtEveryNotice(t *testing.T) {
	const price = 70

	cases := []struct {
		hours float64
		want  float64
		why   string
	}{
		{48, 0, "two days' notice is outside the scale"},
		{24.5, 0, "just outside 24 hours is still free"},
		{24, 0, "exactly 24 hours is not *less than* 24"},
		{23.9, 7, "just inside 24 hours costs 10%"},
		{20, 7, "the case that was overcharged: 10%, not the lot"},
		{18, 7, "exactly 18 is not less than 18, so the 24-hour tier applies"},
		{17.9, 35, "just inside 18 hours costs 50%"},
		{13, 35, "between 12 and 18 costs 50%"},
		{12, 35, "exactly 12 is not less than 12, so the 18-hour tier applies"},
		{11.9, 70, "inside 12 hours forfeits the fee"},
		{0, 70, "no notice at all forfeits the fee"},
	}

	for _, c := range cases {
		if got := CancellationFee(published, price, c.hours); got != c.want {
			t.Errorf("%g hours' notice: fee = %v, want %v (%s)", c.hours, got, c.want, c.why)
		}
	}
}

func TestTheTightestTierWinsNotTheWidest(t *testing.T) {
	// Every tier with a window above the notice given "matches". Taking
	// any of them other than the narrowest overcharges — taking the widest
	// would charge the full fee at 23 hours' notice.
	tier, ok := TierFor(published, 20)
	if !ok {
		t.Fatal("no tier applied at 20 hours")
	}
	if tier.WithinHours != 24 {
		t.Errorf("applied the %g-hour tier, want the 24-hour one", tier.WithinHours)
	}
}

func TestOutsideEveryTierCostsNothing(t *testing.T) {
	// A policy with tiers leaves NoticeHours and FeeValue unset. Falling
	// back to them when no tier matched would read zeroed fields and, worse,
	// charge beyond the published window.
	if _, ok := TierFor(published, 100); ok {
		t.Fatal("a tier applied to a booking 100 hours away")
	}
	if got := CancellationFee(published, 70, 100); got != 0 {
		t.Errorf("fee = %v with four days' notice, want 0", got)
	}
}

func TestTheFreeWindowIsTheWidestTier(t *testing.T) {
	// Reschedule reads this to decide whether a move is too late. Reading
	// the unused NoticeHours field instead would report a zero window and
	// let a customer move a booking minutes beforehand for nothing.
	if got := NoticeWindow(published); got != 24 {
		t.Errorf("window = %v hours, want 24", got)
	}
}

func TestAFlatPolicyIsUnchanged(t *testing.T) {
	// Schools without a published scale keep the single threshold. This is
	// every other deployment, so it must behave exactly as it did.
	flat := CancellationPolicy{NoticeHours: 24, FeeType: FeePercent, FeeValue: 100}

	if got := CancellationFee(flat, 70, 25); got != 0 {
		t.Errorf("outside the window: %v, want 0", got)
	}
	if got := CancellationFee(flat, 70, 5); got != 70 {
		t.Errorf("inside the window: %v, want 70", got)
	}
	if got := NoticeWindow(flat); got != 24 {
		t.Errorf("window = %v, want 24", got)
	}
}

func TestTheDescriptionStatesEveryStep(t *testing.T) {
	// This sentence is shown before payment. If it does not match the
	// tiers it is the same defect in a new place.
	got := DescribePolicy(published)
	for _, want := range []string{"24 hours", "10%", "18 hours", "50%", "12 hours", "100%"} {
		if !strings.Contains(got, want) {
			t.Errorf("description omits %q: %s", want, got)
		}
	}
}
