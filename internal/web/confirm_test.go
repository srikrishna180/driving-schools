package web

import (
	"strings"
	"testing"
)

// Stripe's library has to load from the confirm page, not from the
// fragment htmx swaps into it.
//
// Both script tags once sat together in "confirm-pay". That works on an
// ordinary page load, where the browser holds an inline script until the
// external one above it has arrived, but not through a swap: htmx
// re-creates the elements so they execute, and a dynamically inserted
// external script is async, so the inline one called Stripe() before the
// library existed and threw. The card form never mounted and the Pay
// button never got its click handler, so the payment step was a button
// that did nothing — for guests and signed-in learners alike.
func TestStripeLoadsFromThePageAndNotTheSwappedFragment(t *testing.T) {
	s, h := testServer(t)
	instructor := teach(t, s, "Olive Owner", "automatic")

	page := body(t, h, "/book/confirm?instructor="+instructor+
		"&minutes=60&start=2097-03-05T10:00&transmission=automatic")

	if !strings.Contains(page, "js.stripe.com/v3/") {
		t.Fatal("the confirm page never loads Stripe's library, so a swapped payment step has nothing to call")
	}

	// The swapped half must not carry it. That arrangement looks harmless
	// in a diff, which is exactly why it needs a test.
	if i := strings.Index(page, `id="checkout"`); i >= 0 {
		if strings.Contains(page[i:], "js.stripe.com/v3/") {
			t.Error("Stripe's library is inside #checkout; a swap re-inserts it async and the inline script runs first")
		}
	}
}
