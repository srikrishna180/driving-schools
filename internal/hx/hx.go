// Package hx is the htmx 4 contract, in one place.
//
// htmx talks to the server through a handful of headers. Spreading those
// string literals across handlers is how a rename in htmx 4 turns into a
// week of silent breakage, so they live here with the reasoning attached.
//
// What changed in htmx 4 and matters to a Go server:
//
//   - The request header HX-Trigger became HX-Source, formatted "tag#id".
//     HX-Trigger-Name is gone entirely.
//   - HX-Request-Type is new: "full" or "partial". This is the clean way to
//     decide between rendering a whole page and rendering a fragment, and it
//     replaces sniffing HX-Request.
//   - HX-Trigger-After-Swap and HX-Trigger-After-Settle were removed.
//   - Error responses are now SWAPPED rather than ignored. Only 204 and 304
//     skip the swap. So a 4xx or 5xx must return something that makes sense
//     inside the target, or the user sees a stack trace where a form was.
package hx

import (
	"net/http"
	"strings"
)

// Request headers htmx 4 sends.
const (
	// HeaderRequest is present on every htmx request.
	HeaderRequest = "HX-Request"
	// HeaderRequestType is "full" or "partial" — whether htmx is replacing
	// the whole page or swapping part of it.
	HeaderRequestType = "HX-Request-Type"
	// HeaderSource identifies the element that triggered the request, as
	// "tag#id". Replaces htmx 2's HX-Trigger request header.
	HeaderSource = "HX-Source"
	// HeaderTarget is where the response will be swapped, same "tag#id" form.
	HeaderTarget = "HX-Target"
	// HeaderCurrentURL is the page the request came from.
	HeaderCurrentURL = "HX-Current-URL"
	// HeaderPrompt carries the answer to an hx-prompt.
	HeaderPrompt = "HX-Prompt"
	// HeaderBoosted marks a request from an hx-boost'ed link or form.
	HeaderBoosted = "HX-Boosted"
)

// Response headers htmx 4 still honours.
const (
	HeaderTrigger    = "HX-Trigger"
	HeaderRetarget   = "HX-Retarget"
	HeaderReswap     = "HX-Reswap"
	HeaderReselect   = "HX-Reselect"
	HeaderRedirect   = "HX-Redirect"
	HeaderLocation   = "HX-Location"
	HeaderPushURL    = "HX-Push-Url"
	HeaderReplaceURL = "HX-Replace-Url"
	HeaderRefresh    = "HX-Refresh"
)

// IsRequest reports whether htmx made this request, rather than the browser
// navigating normally.
func IsRequest(r *http.Request) bool {
	return r.Header.Get(HeaderRequest) == "true"
}

// IsPartial reports whether the response should be a fragment.
//
// htmx 4 states this outright in HX-Request-Type instead of leaving the
// server to infer it. A plain browser navigation sends nothing, so the
// zero value correctly means "render the whole page" — which is what makes
// every URL work without JavaScript.
func IsPartial(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get(HeaderRequestType), "partial")
}

// Source is the id of the element that triggered the request.
//
// htmx sends "button#save"; the tag is rarely what a handler wants, so this
// returns just the id. Empty when the element had none.
func Source(r *http.Request) string {
	return idPart(r.Header.Get(HeaderSource))
}

// Target is the id of the element the response will be swapped into.
func Target(r *http.Request) string {
	return idPart(r.Header.Get(HeaderTarget))
}

func idPart(v string) string {
	_, id, found := strings.Cut(v, "#")
	if !found {
		return ""
	}
	return id
}

// Trigger fires a client-side event after the swap.
//
// Named events rather than inline JavaScript: a handler saying
// "booking:cancelled" leaves the page free to decide what that looks like.
func Trigger(w http.ResponseWriter, event string) {
	w.Header().Set(HeaderTrigger, event)
}

// Retarget sends this response somewhere other than the element that asked.
//
// The usual case is an error: a form posts expecting its own body back, and
// the server wants the message in a banner instead.
func Retarget(w http.ResponseWriter, selector string) {
	w.Header().Set(HeaderRetarget, selector)
}

// Reswap overrides the swap style for this response, e.g. "outerHTML".
func Reswap(w http.ResponseWriter, style string) {
	w.Header().Set(HeaderReswap, style)
}

// PushURL changes the address bar without a navigation, so a filtered list
// stays linkable and the back button does the obvious thing.
func PushURL(w http.ResponseWriter, url string) {
	w.Header().Set(HeaderPushURL, url)
}

// SeeOther redirects whichever way the request arrived: HX-Redirect for
// htmx, a normal 303 for a browser with no JavaScript.
func SeeOther(w http.ResponseWriter, r *http.Request, url string) {
	if IsRequest(r) {
		w.Header().Set(HeaderRedirect, url)
		// 204 so htmx performs no swap on the way out.
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

// NoContent ends a request with nothing to swap.
//
// 204 is one of only two statuses htmx 4 will not swap, so it is the way to
// say "this worked, change nothing".
func NoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}
