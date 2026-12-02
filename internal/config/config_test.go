package config

import "testing"

func TestAConfiguredPriceBeatsTheHourlyRate(t *testing.T) {
	// Two hours is sold at $130, not 2 x the $70 rate. The discount is the
	// whole point of configuring it.
	if got := DriveAcademy.PriceForDuration(120, 70); got != 130 {
		t.Fatalf("got %v, want 130", got)
	}
}

func TestUnpricedServicesFallBackToTheRate(t *testing.T) {
	if got := DriveAcademy.PriceForDuration(60, 70); got != 70 {
		t.Fatalf("60 min: got %v, want 70", got)
	}
	if got := DriveAcademy.PriceForDuration(90, 70); got != 105 {
		t.Fatalf("90 min: got %v, want 105", got)
	}
}

func TestEachInstructorsRateApplies(t *testing.T) {
	if got := DriveAcademy.PriceForDuration(60, 75); got != 75 {
		t.Fatalf("got %v, want 75", got)
	}
	// ...except where a flat price is configured, which is not per-person.
	if got := DriveAcademy.PriceForDuration(120, 75); got != 130 {
		t.Fatalf("got %v, want 130", got)
	}
}

func TestADurationNobodySellsStillPrices(t *testing.T) {
	// Custom lengths are allowed, so an unconfigured duration must not be
	// free.
	if got := DriveAcademy.PriceForDuration(45, 80); got != 60 {
		t.Fatalf("got %v, want 60", got)
	}
}

func TestServicesHaveDistinctDurations(t *testing.T) {
	// A booking is resolved by its length, so two services of the same
	// length would make the price ambiguous.
	seen := map[int]bool{}
	for _, s := range DriveAcademy.Services {
		if seen[s.Minutes] {
			t.Fatalf("two services are %d minutes", s.Minutes)
		}
		seen[s.Minutes] = true
	}
}

func TestEveryLessonHasAPositiveLength(t *testing.T) {
	// There is no mode to check any more — the instructor always drives to
	// the learner — so what is left worth asserting is that a lesson is a
	// real span of time.
	for _, s := range DriveAcademy.Services {
		if s.Minutes <= 0 {
			t.Errorf("%s is %d minutes", s.Name, s.Minutes)
		}
	}
}

func TestPackagesAreOptional(t *testing.T) {
	// Leave the list empty and the whole feature disappears — no catalogue
	// page, no links. A plumber sells callouts, not bundles.
	empty := School{}
	if empty.PackagesEnabled() {
		t.Error("a school with no packages should have the feature off")
	}
	if !DriveAcademy.PackagesEnabled() {
		t.Error("Drive Academy sells packages")
	}
}

func TestAPackageIsWorthMoreThanItCosts(t *testing.T) {
	// That gap is the entire reason somebody buys one. A bundle priced at
	// or above its credit value is a worse deal than paying per lesson,
	// which is a configuration mistake worth catching here.
	for _, p := range DriveAcademy.Packages {
		if p.CreditValue < p.Price {
			t.Errorf("%s gives %v credit for %v — worse than paying as you go",
				p.Slug, p.CreditValue, p.Price)
		}
	}
}

func TestTheTenHourBundleActuallySaves(t *testing.T) {
	p, ok := DriveAcademy.PackageBySlug("automatic-gold-package")
	if !ok {
		t.Fatal("the headline bundle is missing")
	}
	if p.Saving() != 100 {
		t.Errorf("saving = %v, want 100", p.Saving())
	}
}

func TestNoBundleCostsMoreThanItIsWorth(t *testing.T) {
	// A negative saving would advertise a discount that charges a premium.
	for _, p := range DriveAcademy.Packages {
		if p.Saving() < 0 {
			t.Errorf("%s: credit %v is below its price %v", p.Slug, p.CreditValue, p.Price)
		}
	}
}

func TestEveryPackageHasWhatAPageNeedsToSellIt(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range DriveAcademy.Packages {
		if seen[p.Slug] {
			t.Errorf("%s appears twice; PackageBySlug would resolve only the first", p.Slug)
		}
		seen[p.Slug] = true

		if p.Slug == "" || p.Name == "" || p.Blurb == "" {
			t.Errorf("%+v is missing a slug, name or blurb", p)
		}
		if p.Price <= 0 {
			t.Errorf("%s is priced at %v", p.Slug, p.Price)
		}
		if len(p.Includes) == 0 {
			t.Errorf("%s lists nothing it includes", p.Slug)
		}
	}
}

func TestASlugFromAURLIsNotEvidenceAPackageExists(t *testing.T) {
	if _, ok := DriveAcademy.PackageBySlug("../../etc/passwd"); ok {
		t.Fatal("an arbitrary slug resolved")
	}
	if _, ok := DriveAcademy.PackageBySlug(""); ok {
		t.Fatal("an empty slug resolved")
	}
}

func TestPackageSlugsAreUnique(t *testing.T) {
	// The slug is the URL and the contract with the marketing site; two
	// the same means one is unreachable.
	seen := map[string]bool{}
	for _, p := range DriveAcademy.Packages {
		if seen[p.Slug] {
			t.Fatalf("duplicate slug %q", p.Slug)
		}
		seen[p.Slug] = true
	}
}
