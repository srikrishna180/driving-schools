package web

import "strings"

// paymentOpenFailed turns a failure to open a payment into something
// worth reading.
//
// "Please try again" is the right answer to a Stripe outage and the
// wrong one to a price that cannot be charged: retrying never fixes a
// misconfigured rate, so the learner tries twice, gives up, and books
// with somebody else. The owner sees nothing — an abandoned checkout
// looks exactly like a visitor who never came — which is how a school
// can lose every booking for a week and only find out by asking.
//
// So when the amount is the problem we say so, and point at the
// school rather than at the customer, who cannot fix it and should
// not keep trying.
func paymentOpenFailed(err error) string {
	if err != nil && strings.Contains(err.Error(), "amount must be greater") {
		return "This lesson's price isn't set up correctly, so we can't " +
			"take payment for it. Please let us know — trying again won't help."
	}
	return "We couldn't start the payment. Please try again."
}
