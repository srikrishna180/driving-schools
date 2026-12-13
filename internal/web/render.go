// Package web is the HTTP layer: routing, templates, and turning a request
// into a call on the domain. No business rule lives here.
package web

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/booking"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

//go:embed templates/*.html
var templateFS embed.FS

// Templates are parsed once at startup. A parse error is a programming
// mistake, so it should stop the server rather than surface as a 500 on the
// one page nobody tested.
var templates = template.Must(
	template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"),
)

// funcs are the formatters templates may call.
//
// Deliberately thin: these read the stored wall-clock strings directly, the
// same way the TypeScript app does, so both render a time identically.
var funcs = template.FuncMap{
	"formatTime":         domain.FormatTime,
	"formatDate":         domain.FormatDate,
	"formatDateLong":     domain.FormatDateLong,
	"formatDateTime":     domain.FormatDateTime,
	"formatDateTimeLong": domain.FormatDateTimeLong,
	// The clock half of a stored date-time, for a list that is already
	// grouped by day.
	"clockOf": func(naive string) string {
		if _, clock, ok := strings.Cut(naive, "T"); ok {
			return clock
		}
		return naive
	},
	"money": func(v float64) string { return fmt.Sprintf("$%.2f", v) },

	// Whole numbers stay whole: "18 lessons", never "18.0".
	"num": func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) },

	// One decimal, and no trailing ".0" — a cancellation rate of 12%
	// should not read as 12.0%.
	// One decimal, then drop a trailing ".0": a rate of 12% should not
	// read as 12.0%, and an hour computed from two julianday values is
	// 0.9999999962747097 before it is rounded.
	"pct1":   oneDecimal,
	"hours1": oneDecimal,

	// The arrow carries the direction, so the figure beside it does
	// not need a minus sign as well.
	"abs": math.Abs,

	// Bar heights. A zero maximum would divide by zero, and a month
	// with no lessons at all is exactly when that happens.
	"barPct": func(v, max int) string {
		if max <= 0 {
			return "0"
		}
		pct := float64(v) / float64(max) * 100
		// A real but tiny value still gets a visible sliver, because a
		// bar of zero height is indistinguishable from no data.
		if v > 0 && pct < 3 {
			pct = 3
		}
		return strconv.FormatFloat(pct, 'f', 1, 64)
	},

	// Utilisation can exceed 100 — an instructor who worked outside
	// their own template — and a bar wider than its track overflows
	// the card, so it is clamped for the width only. The figure
	// printed beside it is never clamped.
	"capPct": func(v float64) string {
		if v < 0 {
			v = 0
		}
		if v > 100 {
			v = 100
		}
		return strconv.FormatFloat(v, 'f', 1, 64)
	},

	"maxLessons": func(ms []booking.MonthPoint) int {
		max := 0
		for _, m := range ms {
			if m.Lessons > max {
				max = m.Lessons
			}
		}
		return max
	},

	"maxDemand": func(ds []booking.DemandSlot) int {
		max := 0
		for _, d := range ds {
			if d.Lessons > max {
				max = d.Lessons
			}
		}
		return max
	},

	// A created_at as better-auth and the ledger write it:
	// "2026-08-31 03:21:10", space-separated and with seconds, rather than
	// the naive wall-clock strings the rest of the app stores. Rendering it
	// raw put "2026-08-31 03:21:10" on a customer's credit history, which
	// is a log line, not a date. The time of day is noise here — what
	// matters is which day the credit arrived.
	"formatStamp": func(v string) string {
		if len(v) < 10 {
			return v
		}
		return domain.FormatDateLong(v[:10])
	},
	// A person's first letter, for the placeholder avatars. Range over
	// runes, not bytes: a name beginning with a non-ASCII letter would
	// otherwise render as half a character.
	// A star row for a rating, so the template holds no glyph arithmetic.
	"stars": func(n int) string {
		if n < 0 {
			n = 0
		}
		if n > 5 {
			n = 5
		}
		return strings.Repeat("★", n) + strings.Repeat("☆", 5-n)
	},
	// A stored status as a person would say it. The column holds
	// "no_show", and rendering it raw put an underscore on screen beside
	// properly written English — small, but it is the kind of thing that
	// makes software look like somebody's database.
	"status": func(v string) string {
		switch v {
		case "no_show":
			return "No show"
		case "":
			return ""
		}
		return strings.ToUpper(v[:1]) + strings.ReplaceAll(v[1:], "_", " ")
	},

	// Every quarter hour, for the time pickers.
	"timeChoices": domain.TimeChoices,

	"asset": assetURL,
	"add":   func(a, b int) int { return a + b },
	"sub":   func(a, b int) int { return a - b },
	// join puts a package's bullet list back into the one-per-line block
	// the owner's textarea edits.
	"join": strings.Join,
	// dict builds a map so one template can be handed several values.
	// Go templates pass a single argument, and the alternative — repeating
	// the action markup once per layout — is how a card and a table end up
	// offering different buttons for the same row.
	"dict": func(pairs ...any) map[string]any {
		out := map[string]any{}
		for i := 0; i+1 < len(pairs); i += 2 {
			if k, ok := pairs[i].(string); ok {
				out[k] = pairs[i+1]
			}
		}
		return out
	},
	"hours": func(h float64) string {
		if h == 1 {
			return "1 hour"
		}
		return fmt.Sprintf("%g hours", h)
	},
	"feeAmount": domain.FormatFee,

	// The same numbers as "hours" and "feeAmount", but bare, for the
	// value of an input. "12 hours" and "100%" are sentences; typing
	// into one and saving it would send the unit back as part of the
	// figure.
	"hoursValue": func(h float64) string { return trimZeros(h) },
	"feeValue":   func(v float64) string { return trimZeros(v) },
	"initial": func(name string) string {
		for _, r := range name {
			return string(r)
		}
		return "?"
	},
	// A float count, for hours: 1 is singular, 1.5 and 0.5 are not.
	"plural1": func(n float64, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	},

	// A percentage for a progress meter, clamped so a value past the cap
	// cannot render a bar wider than its track.
	"pct": func(have, total float64) int {
		if total <= 0 {
			return 0
		}
		p := int(have / total * 100)
		if p < 0 {
			return 0
		}
		if p > 100 {
			return 100
		}
		return p
	},

	"plural": func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	},
}

// detach returns a context that outlives the request.
//
// Mail is sent after the response has gone out. Using the request's own
// context means a browser that disconnects cancels the email somebody is
// waiting for.
func detach(r *http.Request) context.Context {
	return context.WithoutCancel(r.Context())
}

// money formats an amount the one way this app writes amounts. Shared with
// templates so a figure never renders differently depending on whether Go
// or a template produced it.
func money(v float64) string { return fmt.Sprintf("$%.2f", v) }

// render writes a template, choosing a full page or a bare fragment from
// what htmx asked for.
//
// This is the whole no-JavaScript story: a browser sends no htmx headers,
// gets the full page, and every URL works on its own. htmx sends
// HX-Request-Type: partial and gets just the piece it is swapping.
//
// Rendering into a buffer first is not fussiness — writing straight to the
// ResponseWriter means a template error arrives after a 200 and half a page,
// which the browser renders as a broken layout with no clue why.
func render(w http.ResponseWriter, r *http.Request, name string, data any) {
	if hx.IsPartial(r) {
		renderNamed(w, r, name, data, http.StatusOK)
		return
	}
	renderNamed(w, r, "page", pageData{Fragment: name, Data: data}, http.StatusOK)
}

// renderApp writes a signed-in page inside the app shell: sidebar from md
// up, tab bar below. An htmx swap still gets the bare fragment, so the
// chrome is painted once and navigation replaces only the content.
func (s *Server) renderApp(w http.ResponseWriter, r *http.Request, name string, data any, nav string) {
	if hx.IsPartial(r) {
		renderNamed(w, r, name, data, http.StatusOK)
		return
	}
	c, ok := s.chromeFor(r, name, data, nav)
	if !ok {
		// No session resolved, so there is no navigation to draw. The bare
		// shell is still a working page rather than an error.
		renderNamed(w, r, "page", pageData{Fragment: name, Data: data}, http.StatusOK)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	renderNamed(w, r, "app-page", c, http.StatusOK)
}

// pageData wraps a fragment in the full-page shell.
type pageData struct {
	Fragment string
	Data     any
}

// publicData wraps an app fragment in the *website's* chrome.
//
// The booking pages are the one place a customer crosses from the brochure
// into the product. Serving them in the bare app shell made that crossing
// obvious: the red-and-white site handed over to a dark, amber-accented
// page with a one-word header and none of the navigation. Same binary, same
// fragment, website chrome around it.
type publicData struct {
	Fragment string
	Data     any
	Site     sitePage
	// NoIndex marks a page that should stay out of search. Transactional
	// and personal pages only: it was applied to the whole shell, which
	// also hid /packages — the page the ads point at.
	NoIndex bool
}

func renderNamed(w http.ResponseWriter, r *http.Request, name string, data any, status int) {
	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, name, data); err != nil {
		slog.Error("template failed", "template", name, "err", err, "path", r.URL.Path)
		// The target gets something readable rather than a blank swap.
		// htmx 4 swaps error responses, so this has to make sense in place.
		http.Error(w, "Something went wrong rendering this page.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// renderPublic writes a customer-facing app page inside the website chrome.
// htmx swaps still get the bare fragment, so the partial path is unchanged.
func renderPublic(w http.ResponseWriter, r *http.Request, name string, data any, site sitePage) {
	renderPublicIndexed(w, r, name, data, site, noIndexFor(name))
}

// noIndexFor says which public fragments stay out of search.
//
// The booking flow is transactional and the guest pages are personal; a
// package page is a shopfront and belongs in the index.
func noIndexFor(fragment string) bool {
	switch fragment {
	case "book", "confirm", "guest-booking", "booking-success", "reschedule":
		return true
	}
	return false
}

func renderPublicIndexed(w http.ResponseWriter, r *http.Request, name string, data any,
	site sitePage, noIndex bool) {

	if hx.IsPartial(r) {
		renderNamed(w, r, name, data, http.StatusOK)
		return
	}
	// These pages are personal (a customer's credit, a guest's booking) or
	// change as slots are taken, so they are never shared-cached.
	w.Header().Set("Cache-Control", "private, no-store")
	renderNamed(w, r, "public-page", publicData{Fragment: name, Data: data, Site: site, NoIndex: noIndex}, http.StatusOK)
}

// fail renders an error message that is safe to swap into whatever asked.
//
// htmx 4 swaps 4xx and 5xx responses rather than ignoring them, so an error
// must be a usable fragment — otherwise the user watches their form get
// replaced by a stack trace.
func fail(w http.ResponseWriter, r *http.Request, status int, message string) {
	slog.Warn("request refused", "status", status, "path", r.URL.Path, "message", message)
	renderNamed(w, r, "error-note", message, status)
}

// trimZeros prints a number the way somebody would type it: 12, not
// 12.00, and 2.5 kept as 2.5.
// oneDecimal rounds first and tidies second. Formatting a float at
// full precision is how "1 hour" reached the page as
// "0.9999999962747097 h".
func oneDecimal(v float64) string {
	s := strconv.FormatFloat(v, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0")
}

func trimZeros(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	return s
}
