package config

import (
	"errors"
	"testing"
)

// The failure this exists for: an owner types 0 into the hourly rate,
// every lesson prices at nothing, and Stripe refuses to open a
// payment. The booking page goes on advertising the lesson, so the
// learner reaches the card form before it dies — and an abandoned
// checkout is indistinguishable from a visitor who never came.
func TestAZeroRateIsReportedAsUnbookable(t *testing.T) {
	got := DriveAcademy.UnchargeableServices([]Instructor{{Name: "Priya", Rate: 0}})
	if len(got) == 0 {
		t.Fatal("a $0 rate was not reported; this is the case that breaks booking")
	}
	for _, u := range got {
		if u.Price != 0 {
			t.Errorf("%s priced at %v, expected 0", u.Service, u.Price)
		}
		if u.Instructor != "Priya" {
			t.Errorf("instructor = %q", u.Instructor)
		}
		if u.Minimum <= 0 {
			t.Errorf("minimum = %v, want the floor a card can be charged", u.Minimum)
		}
	}
	// Not necessarily every service: one with a fixed price does not
	// follow the hourly rate, so it still sells at $0/hr. That is the
	// right behaviour and worth stating — a warning that claimed the
	// whole school was down would send the owner looking in the wrong
	// place.
	var rateLed int
	for _, svc := range DriveAcademy.Services {
		if svc.Price == 0 {
			rateLed++
		}
	}
	if len(got) != rateLed {
		t.Errorf("reported %d services, want %d — the ones whose price "+
			"follows the hourly rate", len(got), rateLed)
	}
}

// The other half of that: a fixed price is unaffected by the rate
// collapsing, so those lessons keep selling and must not be warned
// about.
func TestAFixedPriceSurvivesAZeroRate(t *testing.T) {
	var fixed *Service
	for i, svc := range DriveAcademy.Services {
		if svc.Price > 0 {
			fixed = &DriveAcademy.Services[i]
			break
		}
	}
	if fixed == nil {
		t.Skip("no fixed-price service configured")
	}
	if got := PriceForService(*fixed, 0); got != fixed.Price {
		t.Errorf("fixed-price %s priced at %v with a $0 rate, want %v",
			fixed.Name, got, fixed.Price)
	}
	for _, u := range DriveAcademy.UnchargeableServices([]Instructor{{Name: "P", Rate: 0}}) {
		if u.Service == fixed.Name {
			t.Errorf("warned about %s, which still sells at its fixed price",
				fixed.Name)
		}
	}
}

// The gap that let it through: PriceAnomalies skips a rate of zero,
// because "longer costs no more than shorter" is true but useless when
// both are free. Between the two checks, no rate goes unexamined.
func TestTheTwoChecksLeaveNoRateUnexamined(t *testing.T) {
	zero := []Instructor{{Name: "Priya", Rate: 0}}
	if len(DriveAcademy.PriceAnomalies(zero)) != 0 {
		t.Error("PriceAnomalies now reports zero rates; this test guards the handover")
	}
	if len(DriveAcademy.UnchargeableServices(zero)) == 0 {
		t.Error("neither check reports a zero rate — the gap is back")
	}
}

func TestAnOrdinaryRateIsNotWarnedAbout(t *testing.T) {
	for _, rate := range []float64{1, 45, 70, 90, 250} {
		got := DriveAcademy.UnchargeableServices([]Instructor{{Name: "P", Rate: rate}})
		if len(got) != 0 {
			t.Errorf("rate %v was called unchargeable: %+v", rate, got)
		}
	}
}

// A rate low enough to price under the card minimum is the same
// failure as zero, and is caught the same way.
func TestARateTooLowToChargeIsAlsoCaught(t *testing.T) {
	// The shortest service at a near-zero rate.
	got := DriveAcademy.UnchargeableServices([]Instructor{{Name: "P", Rate: 0.20}})
	if len(got) == 0 {
		t.Error("a rate that prices under the card minimum was not caught")
	}
}

func TestTheMinimumFollowsTheCurrency(t *testing.T) {
	aud := DriveAcademy
	aud.Currency = "AUD"
	gbp := DriveAcademy
	gbp.Currency = "GBP"
	odd := DriveAcademy
	odd.Currency = "ZZZ"

	if aud.MinimumCharge() != 0.50 {
		t.Errorf("AUD minimum = %v", aud.MinimumCharge())
	}
	if gbp.MinimumCharge() != 0.30 {
		t.Errorf("GBP minimum = %v", gbp.MinimumCharge())
	}
	// A currency nobody listed still has to produce a usable floor,
	// rather than zero, which would switch the check off silently.
	if odd.MinimumCharge() <= 0 {
		t.Errorf("unknown currency gave %v; the check would never fire",
			odd.MinimumCharge())
	}
	lower := DriveAcademy
	lower.Currency = "aud"
	if lower.MinimumCharge() != 0.50 {
		t.Error("the currency lookup is case-sensitive; config could be either")
	}
}

// Keeps a $0 clone honest: no staff at all must not report problems.
func TestNoStaffMeansNoWarnings(t *testing.T) {
	if got := DriveAcademy.UnchargeableServices(nil); len(got) != 0 {
		t.Errorf("warned about nobody: %+v", got)
	}
}

var errAmount = errors.New(`stripe 400: The amount must be greater than or equal to the minimum charge amount`)
