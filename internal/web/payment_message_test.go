package web

import (
	"errors"
	"strings"
	"testing"
)

// "Please try again" is right for an outage and wrong for a price
// that can never be charged: the learner retries, gives up, and books
// elsewhere, and the owner sees nothing at all.
func TestAnUnchargeableAmountDoesNotTellThemToRetry(t *testing.T) {
	err := errors.New(`stripe 400: The amount must be greater than or equal ` +
		`to the minimum charge amount allowed for your account (invalid_request_error)`)

	got := paymentOpenFailed(err)
	if strings.Contains(got, "Please try again") {
		t.Errorf("told the customer to retry something that can never work: %q", got)
	}
	if !strings.Contains(got, "won't help") {
		t.Errorf("did not say retrying is pointless: %q", got)
	}
	// It must not blame the customer for the school's configuration.
	for _, blame := range []string{"your card", "your payment", "declined"} {
		if strings.Contains(strings.ToLower(got), blame) {
			t.Errorf("blamed the customer (%q): %q", blame, got)
		}
	}
}

// A genuine outage keeps the advice that actually helps.
func TestAnOutageStillSaysTryAgain(t *testing.T) {
	for _, err := range []error{
		errors.New("connection refused"),
		errors.New("stripe 500: internal error"),
		errors.New("context deadline exceeded"),
	} {
		if got := paymentOpenFailed(err); !strings.Contains(got, "try again") {
			t.Errorf("%v gave %q, want retry advice", err, got)
		}
	}
}

// Nothing Stripe says reaches the customer verbatim: its errors name
// accounts, intents and internal reasons.
func TestStripesOwnWordsNeverReachTheCustomer(t *testing.T) {
	err := errors.New(`stripe 400: The amount must be greater than or equal to ` +
		`the minimum charge amount allowed for your account acct_1Secret (invalid_request_error)`)
	got := paymentOpenFailed(err)
	for _, leak := range []string{"acct_", "stripe", "invalid_request_error", "400"} {
		if strings.Contains(strings.ToLower(got), strings.ToLower(leak)) {
			t.Errorf("leaked %q to the customer: %q", leak, got)
		}
	}
}

func TestNoErrorStillReadsAsSomethingWentWrong(t *testing.T) {
	if got := paymentOpenFailed(nil); got == "" {
		t.Error("an empty message leaves the form looking like it worked")
	}
}
