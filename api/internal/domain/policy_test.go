package domain

import "testing"

func policy() CancellationPolicy {
	return CancellationPolicy{
		NoticeHours:                   24,
		FeeType:                       FeePercent,
		FeeValue:                      50,
		NoShowFeeType:                 FeeFlat,
		NoShowFeeValue:                35,
		InstructorCancelRefundPercent: 100,
	}
}

func TestNoFeeOutsideTheNoticeWindow(t *testing.T) {
	if got := CancellationFee(policy(), 70, 48); got != 0 {
		t.Fatalf("got %v, want 0", got)
	}
}

func TestFeeAppliesInsideTheNoticeWindow(t *testing.T) {
	if got := CancellationFee(policy(), 70, 2); got != 35 {
		t.Fatalf("got %v, want 35", got)
	}
}

func TestTheNoticeBoundaryIsInclusive(t *testing.T) {
	// Exactly 24 hours' notice is enough notice. An off-by-one here charges
	// somebody who did what the policy asked.
	if got := CancellationFee(policy(), 70, 24); got != 0 {
		t.Fatalf("at exactly the boundary got %v, want 0", got)
	}
}

func TestAFeeNeverExceedsWhatWasPaid(t *testing.T) {
	// A misconfigured policy must not turn a cancellation into a debt.
	p := policy()
	p.FeeType, p.FeeValue = FeeFlat, 500
	if got := CancellationFee(p, 70, 1); got != 70 {
		t.Fatalf("got %v, want the price capped at 70", got)
	}

	p.FeeType, p.FeeValue = FeePercent, 150
	if got := CancellationFee(p, 70, 1); got != 70 {
		t.Fatalf("percent over 100 got %v, want 70", got)
	}
}

func TestAFeeIsNeverNegative(t *testing.T) {
	p := policy()
	p.FeeValue = -10
	if got := CancellationFee(p, 70, 1); got != 0 {
		t.Fatalf("got %v, want 0", got)
	}
}

func TestNoShowFeeIgnoresTheNoticeWindow(t *testing.T) {
	// By the time anyone marks a no-show the lesson time has passed, so
	// there is no notice left to give.
	if got := NoShowFee(policy(), 70); got != 35 {
		t.Fatalf("got %v, want 35", got)
	}
}

func TestSchoolCancellationBypassesThePolicy(t *testing.T) {
	// The customer did nothing wrong, so they get everything back whatever
	// the cancellation terms say.
	if got := InstructorCancelCredit(policy(), 70); got != 70 {
		t.Fatalf("got %v, want 70", got)
	}
}

func TestDescribePolicyIsHonestWhenThereIsNoFee(t *testing.T) {
	p := policy()
	p.FeeValue = 0
	if got := DescribePolicy(p); got != "Free cancellation any time before your booking." {
		t.Fatalf("got %q", got)
	}
}

func TestDescribePolicyNamesTheWindowAndTheFee(t *testing.T) {
	got := DescribePolicy(policy())
	for _, want := range []string{"24 hours", "50%"} {
		if !contains(got, want) {
			t.Errorf("%q missing from %q", want, got)
		}
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}
