package web

import (
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/hx"
)

// consentCookie records what the visitor chose. A name of our own, not a
// vendor's, because the choice outlives whichever tools we happen to use.
const consentCookie = "da_consent"

// consentMaxAge is six months. Long enough not to nag somebody who has
// already answered; short enough that a decision made once does not bind
// them indefinitely.
const consentMaxAge = 182 * 24 * time.Hour

// Tracking is what this deployment has been given keys for.
//
// Every field is empty until its environment variable is set, and every
// tag is written to do nothing when its field is empty. A clone with no
// analytics account must not ship a script tag that 404s, and must not
// show a consent banner asking permission for tools that are not there.
type Tracking struct {
	// PostHogKey and PostHogHost: product analytics. Host is the
	// region's ingestion domain — the EU and US clouds are different
	// addresses and sending to the wrong one silently drops events.
	PostHogKey  string
	PostHogHost string

	// AdsID is the Google Ads account tag, "AW-123456789". Labels name
	// the individual conversions inside it.
	AdsID           string
	AdsBookingLabel string
	AdsPaidLabel    string
	AdsStartedLabel string
}

// LoadTracking reads the environment once, at boot.
//
// Read at module load like the social providers, so adding a key needs a
// restart. That is the honest behaviour: a half-configured tag that
// starts working mid-request is harder to reason about than one that
// needs a deliberate restart.
func LoadTracking() Tracking {
	t := Tracking{
		PostHogKey:      strings.TrimSpace(os.Getenv("POSTHOG_KEY")),
		PostHogHost:     strings.TrimSpace(os.Getenv("POSTHOG_HOST")),
		AdsID:           strings.TrimSpace(os.Getenv("GOOGLE_ADS_ID")),
		AdsBookingLabel: strings.TrimSpace(os.Getenv("GOOGLE_ADS_BOOKING_LABEL")),
		AdsPaidLabel:    strings.TrimSpace(os.Getenv("GOOGLE_ADS_PAID_LABEL")),
		AdsStartedLabel: strings.TrimSpace(os.Getenv("GOOGLE_ADS_STARTED_LABEL")),
	}
	// A key without a host is a misconfiguration, not a region choice.
	if t.PostHogKey != "" && t.PostHogHost == "" {
		t.PostHogHost = "https://us.i.posthog.com"
	}
	return t
}

// Analytics reports whether there is any product analytics to load.
func (t Tracking) Analytics() bool { return t.PostHogKey != "" }

// Ads reports whether there is an advertising tag to load.
func (t Tracking) Ads() bool { return t.AdsID != "" }

// Any reports whether there is anything at all to ask consent for.
//
// This is what decides whether the banner appears. A deployment with no
// keys asks nobody for anything, because there is nothing to permit.
func (t Tracking) Any() bool { return t.Analytics() || t.Ads() }

// consentGiven reports whether this visitor has said yes.
//
// Anything other than an explicit "yes" is a no: an unanswered banner, a
// declined one and a tampered cookie all mean nothing loads. Consent is
// the thing that has to be proved, never the absence of a refusal.
func consentGiven(r *http.Request) bool {
	c, err := r.Cookie(consentCookie)
	return err == nil && c.Value == "yes"
}

// consentAnswered reports whether they have answered at all, either
// way. A "no" is an answer: asking again on the next page is how a
// banner becomes something people click through without reading.
func consentAnswered(r *http.Request) bool {
	c, err := r.Cookie(consentCookie)
	return err == nil && (c.Value == "yes" || c.Value == "no")
}

// handleConsent records the visitor's answer.
//
// A plain form post, so it works before any JavaScript has loaded and
// without the tools it is granting permission for.
func (s *Server) handleConsent(w http.ResponseWriter, r *http.Request) {
	value := "no"
	if r.FormValue("answer") == "yes" {
		value = "yes"
	}

	http.SetCookie(w, &http.Cookie{
		Name:  consentCookie,
		Value: value,
		Path:  "/",
		// First-party and strictly necessary: it records a choice about
		// tracking and is not itself tracking. HttpOnly because nothing
		// in the browser needs to read it — the server decides what to
		// render, so a script cannot be tricked into loading a tag.
		HttpOnly: true,
		Secure:   s.secureCookies(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(consentMaxAge.Seconds()),
	})

	// Back where they were. The banner is on every page, so returning
	// to a fixed one would throw away what they were reading.
	back := r.FormValue("from")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") {
		back = "/"
	}
	hx.SeeOther(w, r, back)
}

// conversionView is one thing worth reporting having happened.
//
// Built by the handler of the page that only exists afterwards, so it
// cannot fire from a form being re-submitted or a back button.
type conversionView struct {
	Consented bool
	// Event is the PostHog event name.
	Event string
	// Value is the money involved, in dollars. Zero where there is
	// none — a booking paid entirely with credit took no new money.
	Value float64
	// Ref de-duplicates: Google counts one conversion per id however
	// many times the page is loaded.
	Ref string
	// Label and SendTo are the Google Ads conversion. Empty when this
	// event is not one, or when no Ads account is configured.
	Label  string
	SendTo string
}

// conversion builds the view for one event.
//
// label is the deployment's Ads label for this kind of conversion; when
// it is empty the event still reaches PostHog and nothing reaches
// Google, which is the right behaviour for a funnel step somebody chose
// not to bid on.
func (s *Server) conversion(r *http.Request, event, label, ref string, value float64) conversionView {
	v := conversionView{
		Consented: consentGiven(r),
		Event:     event,
		Value:     value,
		Ref:       ref,
	}
	if s.tracking.Ads() && label != "" {
		v.Label = label
		v.SendTo = s.tracking.AdsID + "/" + label
	}
	return v
}
