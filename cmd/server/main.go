// Command server runs the booking app.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	// Embeds the IANA timezone database in the binary.
	//
	// Every stored time is wall clock in the school's zone, so resolving
	// "Australia/Brisbane" is not optional — and a scratch image has no
	// /usr/share/zoneinfo. Without this, LoadLocation fails, the code falls
	// back to UTC, and every displayed time silently shifts by ten hours.
	// Costs about 450KB and removes the dependency entirely.
	_ "time/tzdata"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/observe"
	"github.com/srikrishna180/driving-schools/internal/payment"
	"github.com/srikrishna180/driving-schools/internal/reminder"
	"github.com/srikrishna180/driving-schools/internal/store"
	"github.com/srikrishna180/driving-schools/internal/web"
)

// version names the running build in error reports, so a stack trace
// can be read against the code that produced it. Set at build time with
// -ldflags "-X main.version=$(git rev-parse --short HEAD)"; "dev" when
// nobody did.
var version = "dev"

func main() {
	base := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})

	// Error reporting wraps the log handler rather than being called at
	// every failure site: the app already writes its failures with
	// slog.Error, and a second call everyone has to remember is how
	// reporting goes quietly stale. Without SENTRY_DSN this is a no-op
	// and the logs are unchanged.
	flushErrors, reporting := observe.Start(version)
	defer flushErrors()

	if reporting {
		slog.SetDefault(slog.New(observe.SlogHandler{Handler: base}))
	} else {
		slog.SetDefault(slog.New(base))
	}

	dbPath := env("DATABASE_PATH", "./data/app.db")
	addr := ":" + env("PORT", "8080")

	db, err := store.Open(dbPath)
	if err != nil {
		slog.Error("cannot open database", "path", dbPath, "err", err)
		os.Exit(1)
	}
	defer db.Close()

	appURL := env("APP_URL", "http://localhost:8080")
	secret := os.Getenv("BETTER_AUTH_SECRET")
	if secret == "" {
		// Sessions are signed with this. Starting without one would mean
		// every cookie validated against an empty key, so refuse rather
		// than run something that looks fine and is not.
		slog.Error("BETTER_AUTH_SECRET is required")
		os.Exit(1)
	}

	sessions := auth.NewManager(db, secret)
	// Secure cookies in production only: a Secure cookie is never sent over
	// plain http, so development sign-in would silently do nothing.
	sessions.Secure = os.Getenv("APP_ENV") == "production"
	sessions.Domain = os.Getenv("COOKIE_DOMAIN")

	// Opt-in: nil unless both variables are set, which is what keeps a
	// clone without a Google project from showing a broken button.
	google := auth.NewGoogle(
		os.Getenv("GOOGLE_CLIENT_ID"),
		os.Getenv("GOOGLE_CLIENT_SECRET"),
		appURL+"/api/auth/callback/google",
		secret,
	)
	if google != nil {
		slog.Info("google sign-in enabled")
	}

	mail := email.New(os.Getenv("RESEND_API_KEY"), os.Getenv("EMAIL_FROM"), os.Getenv("EMAIL_REPLY_TO"))

	srv := &http.Server{
		Addr: addr,
		Handler: observe.Middleware(web.New(
			db, config.DriveAcademy, sessions, google, secret, appURL,
			payment.New(os.Getenv("STRIPE_SECRET_KEY"), os.Getenv("STRIPE_WEBHOOK_SECRET")),
			os.Getenv("STRIPE_PUBLISHABLE_KEY"),
			mail,
		).Routes(web.Static()), reporting),
		// A client that opens a connection and says nothing must not hold a
		// slot open indefinitely.
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Reminders, the day before a lesson. The terms page has always told
	// customers we would send these and nothing ever did.
	//
	// In-process on a ticker rather than a cron entry: this is one binary
	// on a small box, and a second thing to install and monitor would be a
	// worse trade. Sending is idempotent — a booking is claimed before the
	// mail goes out — so a tick that overlaps the previous one, or a
	// restart mid-pass, cannot email anybody twice.
	//
	// Every fifteen minutes is often enough that the lead time is roughly
	// honoured and rare enough to be invisible on a 512MB droplet.
	remindCtx, stopReminders := context.WithCancel(context.Background())
	defer stopReminders()
	// The school's own name and zone, from the tenants row rather than
	// config: that is where the rest of the app reads them, and a reminder
	// signed with a different name than the confirmation would be odd.
	var schoolName, timezone string
	if err := db.QueryRow("SELECT name, timezone FROM tenants LIMIT 1").
		Scan(&schoolName, &timezone); err != nil {
		slog.Error("cannot read the school; reminders will not run", "err", err)
		stopReminders()
	}
	if timezone == "" {
		timezone = config.DriveAcademy.Timezone
	}
	go (&reminder.Sender{
		DB:          db.DB,
		Mail:        mail,
		SchoolName:  schoolName,
		Timezone:    timezone,
		BookingWord: "lesson",
		LeadHours:   24,
	}).Every(remindCtx, 15*time.Minute)

	// Shut down on SIGTERM rather than dying mid-request: the platform sends
	// one on every deploy, and a booking cut off halfway is a customer who
	// paid and got nothing.
	done := make(chan struct{})
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig

		slog.Info("shutting down")
		stopReminders()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			slog.Error("shutdown", "err", err)
		}
		close(done)
	}()

	slog.Info("listening", "addr", addr, "database", dbPath)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
	<-done
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
