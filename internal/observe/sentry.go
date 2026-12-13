// Package observe reports errors off the box.
//
// A single-tenant app on one droplet has no log aggregation and nobody
// watching journalctl. An error that only ever reaches a log file on a
// machine the owner cannot read is an error nobody hears about until a
// customer complains.
package observe

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	sentryhttp "github.com/getsentry/sentry-go/http"
)

// Start initialises error reporting and returns a flush function.
//
// Without SENTRY_DSN it does nothing. That is the normal state for a
// fresh clone and for development, exactly like the mail sender:
// unconfigured is a valid configuration, not a failure.
func Start(release string) (flush func(), enabled bool) {
	dsn := strings.TrimSpace(os.Getenv("SENTRY_DSN"))
	if dsn == "" {
		return func() {}, false
	}

	env := strings.TrimSpace(os.Getenv("APP_ENV"))
	if env == "" {
		env = "development"
	}

	err := sentry.Init(sentry.ClientOptions{
		Dsn:         dsn,
		Environment: env,
		Release:     release,
		// Errors only. Performance tracing on a server this size costs
		// more in quota than it answers in questions.
		EnableTracing:    false,
		AttachStacktrace: true,
		BeforeSend:       scrub,
	})
	if err != nil {
		slog.Error("sentry would not start; errors stay in the log", "err", err)
		return func() {}, false
	}

	return func() { sentry.Flush(5 * time.Second) }, true
}

// scrub takes personal data out of an event before it leaves the box.
//
// This app's errors are about real people's lessons: an address, a phone
// number or an email in a URL would be shipped to a third party the
// customer never agreed to. Sentry cannot know which of our fields are
// personal, so the decision is made here.
func scrub(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	if event.Request != nil {
		// A query string carries dates, instructor ids and sometimes an
		// email. The path alone says which handler broke, which is the
		// part that helps.
		if i := strings.IndexByte(event.Request.URL, '?'); i >= 0 {
			event.Request.URL = event.Request.URL[:i]
		}
		event.Request.QueryString = ""
		event.Request.Cookies = ""
		event.Request.Data = ""
		for h := range event.Request.Headers {
			switch strings.ToLower(h) {
			case "cookie", "authorization", "x-forwarded-for":
				delete(event.Request.Headers, h)
			}
		}
	}
	// Never the signed-in person's identity. Knowing which user hit a
	// bug is occasionally useful and always a disclosure.
	event.User = sentry.User{}
	return event
}

// SlogHandler forwards error-level log records to Sentry.
//
// A handler rather than a call at every site: the app already logs its
// failures with slog.Error, and asking every future one to remember a
// second call is how reporting goes quietly stale. Everything still
// reaches the usual output as well.
type SlogHandler struct {
	slog.Handler
}

func (h SlogHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		hub := sentry.CurrentHub().Clone()
		// Attribute values are written by the call site, not by a
		// visitor; scrub covers the request itself.
		fields := sentry.Context{}
		r.Attrs(func(a slog.Attr) bool {
			fields[a.Key] = a.Value.String()
			return true
		})

		hub.WithScope(func(scope *sentry.Scope) {
			if len(fields) > 0 {
				scope.SetContext("log", fields)
			}
			scope.SetLevel(sentry.LevelError)
			hub.CaptureMessage(r.Message)
		})
	}
	return h.Handler.Handle(ctx, r)
}

// WithAttrs and WithGroup keep the wrapper transparent. Without them
// slog.With(...) unwraps back to the plain handler and stops reporting.
func (h SlogHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return SlogHandler{h.Handler.WithAttrs(as)}
}

func (h SlogHandler) WithGroup(name string) slog.Handler {
	return SlogHandler{h.Handler.WithGroup(name)}
}

// Middleware gives reported errors their request, and catches panics.
//
// Without it the slog handler still reports, but every event arrives
// with no idea which URL produced it — and a handler that panics
// reports nothing at all, because net/http quietly recovers it per
// connection and the customer just sees a dead page.
//
// Returns the handler untouched when reporting is off, so a clone with
// no DSN pays nothing and behaves identically.
func Middleware(h http.Handler, enabled bool) http.Handler {
	if !enabled {
		return h
	}
	// Repanic so net/http's own recovery still ends the request the way
	// it always did; this only adds the report. Without it Sentry
	// swallows the panic and the client waits for a response that is
	// never written.
	return sentryhttp.New(sentryhttp.Options{
		Repanic: true,
		// Errors only, so there is no transaction to wait on.
		Timeout: 2 * time.Second,
	}).Handle(h)
}
