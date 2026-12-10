package domain

import (
	"fmt"
	"sort"
	"strings"
)

// Cancellation fees — the only place this maths lives.
//
// Fees are real money and the rules are easy to get subtly wrong, so no
// handler may compute one itself.

// FeeType says whether a fee is a fixed amount or a share of the price.
type FeeType string

const (
	FeeFlat    FeeType = "flat"
	FeePercent FeeType = "percent"
)

// FeeTier is one step of a sliding cancellation scale: cancel with less
// than WithinHours notice and this fee applies.
//
// Tiers exist because a single threshold cannot express what most schools
// actually publish. Drive Academy's terms promise 10% inside 24 hours, 50%
// inside 18 and the full fee inside 12, and the software charged the full
// fee at every one of them — a customer cancelling 20 hours ahead was told
// they would lose $7 and lost $70.
type FeeTier struct {
	WithinHours float64
	FeeType     FeeType
	FeeValue    float64
}

// CancellationPolicy is one school's terms.
type CancellationPolicy struct {
	// Tiers, innermost first, is the published scale. When it is empty the
	// single NoticeHours/FeeValue pair below applies instead, which is what
	// every school had before tiers existed.
	Tiers []FeeTier

	NoticeHours                   float64
	FeeType                       FeeType
	FeeValue                      float64
	NoShowFeeType                 FeeType
	NoShowFeeValue                float64
	InstructorCancelRefundPercent float64
}

// feeFrom resolves a fee, clamped to between nothing and the whole price.
// A percentage over 100 or a flat fee above what was paid would otherwise
// turn a cancellation into a debt.
func feeFrom(t FeeType, value, price float64) float64 {
	raw := value
	if t == FeePercent {
		raw = price * value / 100
	}
	if raw < 0 {
		return 0
	}
	if raw > price {
		return price
	}
	return raw
}

// CancellationFee is what a customer forfeits by cancelling.
//
// Outside the notice window there is no fee; inside it the policy applies.
// The customer accepted these terms, which is why this path credits rather
// than refunds.
func CancellationFee(p CancellationPolicy, price, hoursUntilBooking float64) float64 {
	if tier, ok := TierFor(p, hoursUntilBooking); ok {
		return feeFrom(tier.FeeType, tier.FeeValue, price)
	}
	if len(p.Tiers) > 0 {
		// A scale was published and this cancellation is outside all of
		// it, so there is nothing to charge. Falling through to the flat
		// fee here would charge the customer beyond the published window.
		return 0
	}
	if hoursUntilBooking >= p.NoticeHours {
		return 0
	}
	return feeFrom(p.FeeType, p.FeeValue, price)
}

// TierFor finds the step that applies to a given amount of notice.
//
// The tightest tier wins: with 10% inside 24 hours and 50% inside 18, twenty
// hours' notice is inside 24 but not inside 18, so it costs 10%. Picking the
// *largest* matching window instead would charge everyone the innermost fee,
// which is the bug this replaces.
func TierFor(p CancellationPolicy, hoursUntilBooking float64) (FeeTier, bool) {
	var best FeeTier
	found := false
	for _, t := range p.Tiers {
		if hoursUntilBooking >= t.WithinHours {
			continue // more notice than this tier covers
		}
		if !found || t.WithinHours < best.WithinHours {
			best, found = t, true
		}
	}
	return best, found
}

// NoticeWindow is the point beyond which a cancellation is free.
func NoticeWindow(p CancellationPolicy) float64 {
	if len(p.Tiers) == 0 {
		return p.NoticeHours
	}
	widest := 0.0
	for _, t := range p.Tiers {
		if t.WithinHours > widest {
			widest = t.WithinHours
		}
	}
	return widest
}

// NoShowFee always applies: by the time anyone can mark a no-show, the
// appointment time has already passed, so the notice window is meaningless.
func NoShowFee(p CancellationPolicy, price float64) float64 {
	return feeFrom(p.NoShowFeeType, p.NoShowFeeValue, price)
}

// InstructorCancelCredit is what a customer gets back when the school
// cancels. It bypasses the policy entirely — they did nothing wrong, and a
// supplier that fails to supply cannot charge for it.
func InstructorCancelCredit(p CancellationPolicy, price float64) float64 {
	return round2(price * p.InstructorCancelRefundPercent / 100)
}

// FormatFee renders a fee the way a customer reads it.
func FormatFee(t FeeType, value float64) string {
	if t == FeePercent {
		return fmt.Sprintf("%g%%", value)
	}
	return fmt.Sprintf("$%.2f", value)
}

// DescribePolicy puts the terms in a sentence, for showing before payment.
// Fees are real money, so the terms should not live only in the admin UI.
func DescribePolicy(p CancellationPolicy) string {
	if len(p.Tiers) > 0 {
		return describeTiers(p)
	}
	if p.FeeValue <= 0 {
		return "Free cancellation any time before your booking."
	}
	window := fmt.Sprintf("%g hours", p.NoticeHours)
	if p.NoticeHours == 1 {
		window = "1 hour"
	}
	return fmt.Sprintf(
		"Cancel more than %s before your booking and you'll be credited in full. Inside %s, a %s fee applies.",
		window, window, FormatFee(p.FeeType, p.FeeValue),
	)
}

// describeTiers states the scale in the order a customer meets it: most
// notice first. Generated from the same values that charge the fee, so the
// sentence a customer reads and the amount they are charged cannot drift.
func describeTiers(p CancellationPolicy) string {
	steps := append([]FeeTier(nil), p.Tiers...)
	sort.Slice(steps, func(i, j int) bool { return steps[i].WithinHours > steps[j].WithinHours })

	parts := make([]string, 0, len(steps))
	for _, t := range steps {
		parts = append(parts, fmt.Sprintf("under %s, %s",
			formatHours(t.WithinHours), FormatFee(t.FeeType, t.FeeValue)))
	}
	return fmt.Sprintf(
		"Cancel more than %s before your booking and you'll be credited in full. After that: %s of the booking fee.",
		formatHours(NoticeWindow(p)), strings.Join(parts, "; "),
	)
}

func formatHours(h float64) string {
	if h == 1 {
		return "1 hour"
	}
	return fmt.Sprintf("%g hours", h)
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}
