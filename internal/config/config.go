// Package config holds what differs between driving schools.
//
// This is the file you edit when cloning the app for another school. Code
// stays identical across every deployment, so anything that varies belongs
// here — and nothing here reads the environment, so it is safe to hand to
// a template.
//
// Scope: this app runs ONE kind of business, a driving school. It used to
// carry presets for clinics and trades, which meant every screen asked
// "what do we call this" and every service carried a mode and a pricing
// strategy that only ever took one value. That machinery is gone. A lesson
// is a lesson, an instructor is an instructor, and the instructor always
// drives to the learner.
package config

import "github.com/srikrishna180/driving-schools/internal/domain"

// Service is a lesson length a school sells.
//
// There is no `mode`: a driving school collects the learner, always. That
// is why checkout asks where to come and why the pickup address is
// required rather than optional.
//
// There is no `pricing`: a lesson is priced before it happens. Quoting
// after the fact belongs to trades, not here.
type Service struct {
	// Shown on the booking page.
	Name    string
	Minutes int
	// Longer copy under the name.
	Description string
	// Flat price in dollars. Zero prices from the instructor's hourly rate
	// instead (rate × minutes / 60) — right for a school where each
	// instructor charges their own.
	Price float64
}

// Package is a prepaid bundle, bought up front and spent on lessons later.
//
// Optional: leave Packages empty and the whole feature disappears — no
// catalogue page, no links, nothing rendered.
//
// They work through the credit ledger. The learner pays Price and
// CreditValue lands in their balance, which checkout then spends. The two
// differ because a bundle is discounted: ten hours at $70 is $700 of
// lessons, sold for $600.
type Package struct {
	// Slug appears in the URL and must match the marketing site's own
	// list — that pairing is the only contract between the two repos.
	Slug        string
	Name        string
	Price       float64
	CreditValue float64
	Blurb       string
	Includes    []string
	Note        string
}

// Saving is what the bundle is worth minus what it costs.
func (p Package) Saving() float64 { return p.CreditValue - p.Price }

// School is one driving school's configuration.
type School struct {
	Services []Service

	// How finely start times are offered. Separate from the template's
	// slot size on purpose: with a 60 minute grid a 90 minute lesson can
	// only start on the hour, so a 9-5 day never offers 15:30.
	SlotStepMinutes int

	// Let a learner pick several times in one go and pay together.
	AllowMultipleSlots bool
	MaxSlotsPerBooking int

	MinimumNoticeHours float64

	// CancellationTiers is the published sliding scale, innermost first.
	//
	// It lives here rather than in the database because it is the same
	// text as the terms of service: changing it is a deploy and a notice
	// to customers, not an afternoon's setting. The terms page renders
	// from this slice, so what is promised and what is charged are one
	// value. They were two, and they disagreed.
	CancellationTiers []domain.FeeTier

	// Minutes to leave free either side of a lesson, for driving between
	// pickups. Zero turns it off.
	TravelBufferMinutes int

	BookingWindowDays int
	Currency          string
	Timezone          string

	// Empty switches prepaid bundles off entirely.
	Packages []Package

	// Transmissions a learner can choose between — for a driving school,
	// automatic and manual.
	//
	// Empty means the question is never asked, which is right for every
	// clone that does not teach driving: a clinic has no opinion about
	// gearboxes. Same shape as the online-methods list, for the same
	// reason — a business that only does one thing should not see a
	// picker with one option on it.
	//
	// This is a constraint rather than a preference. An instructor
	// teaches in the car they own, so the choice decides who can take the
	// booking at all, not just what gets written on it.
	Transmissions []Transmission

	// The learner-logbook concession this jurisdiction grants. A zero
	// Multiplier switches it off, which is what every clone that does
	// not teach driving wants.
	Logbook domain.LogbookRule
}

// Transmission is one gearbox a lesson can be taught in.
type Transmission struct {
	// Stored on the instructor and the booking. Keep it stable: it is in
	// the database, unlike Label.
	Value string
	Label string
	// Longer copy under the label on the booking page.
	Note string
}

// TransmissionLabel turns a stored value back into what a person reads,
// falling back to the value itself so an old booking whose option has
// since been removed still says something true.
func (s School) TransmissionLabel(value string) string {
	for _, t := range s.Transmissions {
		if t.Value == value {
			return t.Label
		}
	}
	return value
}

// HasTransmission reports whether a value is one this school offers. The
// server checks every submitted value against this — the booking page is
// a list of links, and a link can be edited.
func (s School) HasTransmission(value string) bool {
	for _, t := range s.Transmissions {
		if t.Value == value {
			return true
		}
	}
	return false
}

// DriveAcademy is the configuration this deployment runs.
var DriveAcademy = School{
	Services: []Service{
		{Name: "1 hour lesson", Minutes: 60},
		{Name: "1.5 hour lesson", Minutes: 90},
		// Two hours is sold at a discount, not 2 × the hourly rate.
		{Name: "2 hour lesson", Minutes: 120, Price: 130},
	},

	SlotStepMinutes:    30,
	AllowMultipleSlots: true,
	MaxSlotsPerBooking: 4,
	MinimumNoticeHours: 2,

	// Straight from the terms of service.
	CancellationTiers: []domain.FeeTier{
		{WithinHours: 12, FeeType: domain.FeePercent, FeeValue: 100},
		{WithinHours: 18, FeeType: domain.FeePercent, FeeValue: 50},
		{WithinHours: 24, FeeType: domain.FeePercent, FeeValue: 10},
	},
	// Every lesson is a pickup at the learner's address, so the instructor
	// needs time to drive between them.
	TravelBufferMinutes: 30,
	BookingWindowDays:   60,

	// Queensland: an hour with an accredited instructor counts as three
	// logbook hours, up to ten instructor hours, against the hundred a
	// learner needs. Every school advertises the rule; this one tells a
	// learner where they actually stand against it.
	Logbook: domain.LogbookRule{
		Multiplier:         3,
		MaxInstructorHours: 10,
		TotalRequired:      100,
	},

	Transmissions: []Transmission{
		{Value: "automatic", Label: "Automatic",
			Note: "Simplest route to a licence"},
		{Value: "manual", Label: "Manual",
			Note: "No transmission restriction on your licence"},
	},
	Currency: "AUD",
	Timezone: "Australia/Brisbane",

	// CreditValue is the lesson value the learner receives; Price is what
	// they pay. The gap is the discount.
	//
	// SLUGS MUST MATCH the marketing site's own list.
	Packages: []Package{
		// Credit is the single-lesson rate times the hours, so the saving a
		// bundle advertises is arithmetic rather than a number someone typed.
		// The two packages that include car hire are priced as services, not
		// as credit, so their credit equals their price.
		{
			Slug: "starter-kit", Name: "Starter Kit",
			Price: 198, CreditValue: 210,
			Blurb: "Three hours for new learners, at $66 an hour.",
			Includes: []string{
				"3 hours of driving lessons",
				"Tailored instruction from experienced instructors",
			},
			Note: "New learners only, one per person. Valid 12 months. Not redeemable for a night lesson.",
		},
		{
			Slug: "automatic-1-hour-voucher", Name: "1 Hour Voucher",
			Price: 70, CreditValue: 70,
			Blurb:    "A single one-hour automatic lesson.",
			Includes: []string{"1 x 1hr automatic driving lesson"},
		},
		{
			Slug: "automatic-2-hour-voucher", Name: "2 Hour Voucher",
			Price: 130, CreditValue: 140,
			Blurb:    "A single two-hour automatic lesson.",
			Includes: []string{"1 x 2hr automatic driving lesson"},
		},
		{
			Slug: "automatic-silver-package", Name: "Silver Package",
			Price: 325, CreditValue: 350,
			Blurb:    "Five hours of automatic lessons.",
			Includes: []string{"5 x 1hr automatic driving lesson"},
		},
		{
			Slug: "automatic-gold-package", Name: "Gold Package",
			Price: 600, CreditValue: 700,
			Blurb: "Ten hours of automatic lessons, at a discount.",
			Includes: []string{
				"10 hours of driving lessons",
				"Split as 10 x 1 hour or 5 x 2 hour, at your instructor's discretion",
			},
			Note: "Credit never expires and can be used on any lesson length.",
		},
		{
			Slug: "automatic-test-day-package", Name: "Test Day Package",
			Price: 180, CreditValue: 180,
			Blurb: "A warm-up lesson and the car for your test.",
			Includes: []string{
				"Pick-up and drop-off from your home or chosen location",
				"1hr warm-up lesson before the test (TMR asks you to check in 20 minutes early, so the drive is about 40 minutes)",
				"Car hire for the test, checked and approved for testing",
				"Your instructor attends for the debrief",
			},
			Note: "Excludes the TMR booking fee. Book it for 1hr before your test — that is when we collect you.",
		},
		{
			Slug: "automatic-grand-master-package", Name: "Grand Master Package",
			Price: 770, CreditValue: 770,
			Blurb: "Ten lessons and everything you need on test day.",
			Includes: []string{
				"10 x 1hr automatic driving lessons",
				"Pick-up and drop-off before your driving test",
				"1 x warm-up lesson before your driving test",
				"Car hire for your driving test",
			},
			Note: "Excludes the TMR booking fee.",
		},
	},
}

// ServiceByMinutes finds the configured lesson of a given length.
func (s School) ServiceByMinutes(minutes int) (Service, bool) {
	for _, svc := range s.Services {
		if svc.Minutes == minutes {
			return svc, true
		}
	}
	return Service{}, false
}

// PackageBySlug finds a bundle. The second return says whether it exists —
// a slug from a URL is not evidence that it does.
func (s School) PackageBySlug(slug string) (Package, bool) {
	for _, p := range s.Packages {
		if p.Slug == slug {
			return p, true
		}
	}
	return Package{}, false
}

// PackagesEnabled reports whether this school sells bundles at all.
func (s School) PackagesEnabled() bool { return len(s.Packages) > 0 }

// PriceForService is what a lesson costs with this instructor.
//
// A configured price wins, so a discounted block keeps its discount — two
// hours is sold at $130, not 2 × the $70 hourly rate.
func PriceForService(svc Service, hourlyRate float64) float64 {
	if svc.Price > 0 {
		return svc.Price
	}
	return round2(hourlyRate * float64(svc.Minutes) / 60)
}

// PriceForDuration is the single source of truth for pricing a lesson, so
// the calendar and the confirm page cannot disagree.
//
// NEVER take a price from the client. The form submits which lesson was
// chosen; the amount is derived here. A hidden price input was exploitable.
func (s School) PriceForDuration(minutes int, hourlyRate float64) float64 {
	if svc, ok := s.ServiceByMinutes(minutes); ok {
		return PriceForService(svc, hourlyRate)
	}
	return round2(hourlyRate * float64(minutes) / 60)
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}
