package web

import (
	"database/sql"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/marketing"
	"github.com/srikrishna180/driving-schools/internal/payment"
	"github.com/srikrishna180/driving-schools/internal/store"
)

//go:embed static
var staticFS embed.FS

// Static is the embedded asset directory: htmx and the stylesheet travel
// inside the binary, so the deployed artifact is one file with nothing
// beside it to go missing.
func Static() http.FileSystem {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic("web: static assets missing from the binary: " + err.Error())
	}
	return http.FS(sub)
}

// Server holds what every handler needs. Dependencies are fields rather than
// package globals so a test can hand it a different database and a fixed
// clock.
type Server struct {
	db  *store.DB
	cfg config.School
	// content is the public website's copy. Separate from cfg because one
	// is what the business sells and the other is what the brochure says
	// about it; a price belongs in cfg, a paragraph belongs here.
	content  marketing.Site
	sessions *auth.Manager
	// google is nil unless the deployment configured a Google project, so
	// a clone without one never shows a button that dies at the redirect.
	google *auth.Google
	// secret signs calendar feed URLs and guest links. Held here because
	// those credentials live in a URL rather than a session.
	secret string
	// appURL is this deployment's public origin, used to build the feed URL
	// a staff member pastes into their calendar. Stated rather than derived
	// from the request: behind a TLS-terminating proxy the request that
	// reaches us is plain http, and a feed URL beginning http:// is one
	// Apple will refuse to subscribe to.
	appURL string
	// stripe is nil when the deployment has no keys, which is a valid
	// state: a clone can take bookings before payments are set up.
	stripe *payment.Client
	// stripeKey is the publishable key, safe in the browser by design — it
	// only identifies the account to Stripe.
	stripeKey string
	// mail never returns an error into a caller's path; see internal/email.
	mail email.Sender
	// Failed sign-ins per email address. Without a throttle the login form
	// is an online password guesser with unlimited attempts.
	loginLimiter *limiter
	// Harder than sign-in: this one sends mail to an address the caller
	// chose, so it is a way to flood somebody's inbox without a limit.
	resetLimiter   *limiter
	contactLimiter *limiter
	// catalogue caches what the school sells, which moved out of cfg and
	// into the database so the owner can change it.
	catalogue catalogueCache
	// tracking holds whatever analytics and advertising keys this
	// deployment was given. Empty is the normal state for a fresh
	// clone, and every tag is written to do nothing when it is.
	tracking Tracking

	// Now is injectable: half the behaviour here depends on the time, and a
	// test that uses the real clock is a test that fails one day a year.
	Now func() time.Time
}

// secureCookies mirrors the session manager: cookies are Secure wherever
// sessions are, so a deployment does not end up with one of the two
// marked and the other not.
func (s *Server) secureCookies() bool { return s.sessions.Secure }

func New(db *store.DB, cfg config.School, sessions *auth.Manager, google *auth.Google, secret, appURL string,
	stripeClient *payment.Client, stripeKey string, mail email.Sender) *Server {
	return &Server{
		db:        db,
		cfg:       cfg,
		content:   marketing.DriveAcademy,
		sessions:  sessions,
		google:    google,
		secret:    secret,
		appURL:    strings.TrimSuffix(appURL, "/"),
		tracking:  LoadTracking(),
		stripe:    stripeClient,
		stripeKey: stripeKey,
		mail:      mail,
		// Five attempts a minute: generous for someone who mistypes, useless
		// for anyone working through a word list.
		loginLimiter: newLimiter(5, time.Minute),
		resetLimiter: newLimiter(3, 15*time.Minute),
		// Same reasoning as the reset form: it mails somebody on an
		// anonymous caller's say-so.
		contactLimiter: newLimiter(3, 15*time.Minute),
		Now:            time.Now,
	}
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Routes builds the mux.
//
// net/http's own pattern matching, no framework: method and path parameters
// have been in the standard library since 1.22, and a router dependency
// would earn nothing here.
func (s *Server) Routes(staticDir http.FileSystem) http.Handler {
	mux := http.NewServeMux()

	// The public website. "/" is the brochure for everyone, signed in or
	// not: an owner looking at their own home page should see what a
	// customer sees, and the navigation carries them to the dashboard.
	// It used to redirect by role, which meant staff could not view the
	// site they were selling.
	mux.HandleFunc("GET /{$}", s.handleSiteHome)
	mux.HandleFunc("GET /lessons", s.handleSiteLessons)
	mux.HandleFunc("GET /instructors", s.handleSiteInstructors)
	mux.HandleFunc("GET /testimonials", s.handleSiteTestimonials)
	mux.HandleFunc("GET /service-areas", s.handleSiteAreas)
	mux.HandleFunc("GET /videos", s.handleSiteVideos)
	mux.HandleFunc("GET /contact", s.handleSiteContact)
	mux.HandleFunc("POST /contact", s.handleSiteContactSend)
	mux.HandleFunc("GET /terms", s.handleSiteTerms)
	mux.HandleFunc("GET /privacy", s.handleSitePrivacy)
	mux.HandleFunc("GET /thank-you", s.handleSiteThankYou)

	// Apple fetches this exact path to verify the domain before it will
	// offer Apple Pay. It lived in the marketing repo's public directory;
	// this binary answers for the domain now, so it has to serve it.
	mux.HandleFunc("GET /.well-known/apple-developer-merchantid-domain-association", s.handleAppleMerchant)

	// Generated from the routes and the package list, so neither can
	// drift from what is actually served.
	// A plain form post, so the choice can be made before any of the
	// JavaScript it governs has loaded.
	mux.HandleFunc("POST /consent", s.handleConsent)
	mux.HandleFunc("GET /robots.txt", s.handleRobots)
	mux.HandleFunc("GET /sitemap.xml", s.handleSitemap)

	// The React site's URLs, kept alive. These are indexed and printed on
	// things; letting them 404 would throw away the site's search ranking
	// on the day it moved. 301, because the move is permanent.
	mux.HandleFunc("GET /package/{slug}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/packages/"+r.PathValue("slug"), http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /services", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/lessons", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /services/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/lessons", http.StatusMovedPermanently)
	})

	// Anything unmatched gets the site's own 404 rather than bare text.
	mux.HandleFunc("GET /", s.handleSiteNotFound)
	// Public
	mux.HandleFunc("GET /book", s.handleBook)
	mux.HandleFunc("GET /slots", s.handleSlots)
	mux.HandleFunc("GET /book/confirm", s.handleConfirm)
	mux.HandleFunc("POST /book/confirm", s.handlePay)
	mux.HandleFunc("GET /booking/{id}", s.handleGuestBooking)

	// Verified by signature, not a session: this arrives from Stripe's
	// servers with no cookie attached.
	mux.HandleFunc("POST /api/stripe/webhook", s.handleStripeWebhook)
	mux.HandleFunc("GET /health", s.handleHealth)

	// The JSON API the React front end is written against. Served by this
	// same binary and the same session cookie, so there is one place a
	// price or a slug is decided.
	s.apiRoutes(mux)
	// The phone app's endpoints, authenticated by a bearer token rather
	// than the cookie. See internal/web/apiv1.go.
	s.appAPIRoutes(mux)
	mux.HandleFunc("GET /packages", s.handlePackages)
	mux.HandleFunc("GET /packages/{slug}", s.handleBuyPackage)

	// Authenticated by the token in the URL: a calendar app cannot log in.
	mux.HandleFunc("GET /calendar/{id}", s.handleCalendarFeed)

	// Sign in
	mux.HandleFunc("GET /login", s.handleLoginForm)
	mux.HandleFunc("POST /login", s.handleLogin)
	mux.HandleFunc("POST /logout", s.handleLogout)
	// Any signed-in person, whatever their role. It can only ever touch
	// the account behind the session making the request.
	mux.HandleFunc("POST /password", s.handleChangePassword)
	mux.HandleFunc("GET /forgot-password", s.handleForgotForm)
	mux.HandleFunc("POST /forgot-password", s.handleForgot)
	mux.HandleFunc("GET /reset-password", s.handleResetForm)
	mux.HandleFunc("POST /reset-password", s.handleReset)

	// The callback path matches what is registered with Google, and what
	// better-auth used, so the console entry needs no change.
	mux.HandleFunc("GET /api/auth/signin/google", s.handleGoogleStart)
	mux.HandleFunc("GET /api/auth/callback/google", s.handleGoogleCallback)

	// Staff — every one behind requireStaff, so a route added here cannot
	// be forgotten on the way in.
	mux.HandleFunc("GET /dashboard", s.requireStaff(s.handleDashboard))
	mux.HandleFunc("GET /bookings", s.requireStaff(s.handleBookings))
	mux.HandleFunc("GET /availability", s.requireStaff(s.handleAvailability))
	// Owner-only: the list carries contact details and spending for people
	// an individual instructor never teaches.
	mux.HandleFunc("GET /clients", s.requireOwner(s.handleClients))
	// Also owner-only: it names customers and staff across the whole school.
	mux.HandleFunc("GET /insights", s.requireOwner(s.handleInsights))
	mux.HandleFunc("GET /activity", s.requireOwner(s.handleActivity))
	// Owner-only: it shows colleagues' addresses and can grant owner powers.

	// Customers — a separate boundary from staff, so neither sees the
	// other's navigation over their own account.
	mux.HandleFunc("GET /my-bookings", s.requireCustomer(s.handleMyBookings))
	// Moving a booking, which is an update in place rather than a cancel
	// and rebook — see internal/booking/reschedule.go.
	// The credit ledger, a printable receipt, the waiting list, and the
	// page Stripe returns to.
	mux.HandleFunc("GET /my-credit", s.requireCustomer(s.handleMyCredit))
	mux.HandleFunc("GET /my-bookings/{id}/receipt", s.requireCustomer(s.handleReceipt))
	// Public: Stripe returns guests here, and a guest has no session.
	mux.HandleFunc("GET /booking/success", s.handleBookingSuccess)
	mux.HandleFunc("POST /waitlist", s.requireCustomer(s.handleJoinWaitlist))
	mux.HandleFunc("GET /my-bookings/{id}/reschedule", s.handleReschedulePage)
	mux.HandleFunc("GET /my-bookings/{id}/reschedule/slots", s.handleRescheduleSlots)
	mux.HandleFunc("POST /my-bookings/{id}/reschedule", s.handleRescheduleSave)
	mux.HandleFunc("POST /my-bookings/{id}/cancel", s.requireCustomer(s.handleCancelOwnBooking))
	mux.HandleFunc("POST /my-bookings/logbook", s.requireCustomer(s.handleLogbookToggle))
	mux.HandleFunc("GET /my-account", s.requireCustomer(s.handleMyAccount))
	mux.HandleFunc("POST /my-account", s.requireCustomer(s.handleSaveDetails))
	mux.HandleFunc("POST /availability", s.requireStaff(s.handleAvailabilitySave))
	// Refunds move money out of the business, so they are owner-only at
	// the route rather than by hiding a button.
	// One learner's history, and the note for each lesson. Owner-gated the
	// same way the list is: it carries contact details and spending.
	// Taking a booking over the phone. Staff, not owner: an instructor
	// answering their own phone books their own diary.
	// Owner-only: this page names every colleague's rate and email.
	mux.HandleFunc("GET /catalogue", s.requireOwner(s.handleCatalogue))
	mux.HandleFunc("POST /catalogue", s.requireOwner(s.handleCatalogueSave))
	mux.HandleFunc("GET /settings", s.requireStaff(s.handleSettings))
	mux.HandleFunc("POST /settings", s.requireOwner(s.handleSettingsSave))
	mux.HandleFunc("GET /bookings/new", s.requireStaff(s.handleNewBooking))
	mux.HandleFunc("GET /bookings/new/slots", s.requireStaff(s.handleNewBookingSlots))
	mux.HandleFunc("POST /bookings/new", s.requireStaff(s.handleCreateBooking))
	mux.HandleFunc("GET /clients/{id}", s.requireOwner(s.handleClientDetail))
	// Writing a note is open to the instructor who taught the lesson, so
	// this one is staff rather than owner; the handler checks which.
	mux.HandleFunc("POST /bookings/{id}/note", s.requireStaff(s.handleSaveNote))
	mux.HandleFunc("POST /bookings/{id}/refund", s.requireOwner(s.handleRefund))
	mux.HandleFunc("POST /bookings/{id}/action", s.requireStaff(s.handleBookingAction))

	// Wrapped, so the assets carry a cache policy. Without this they went
	// out with no Cache-Control at all, which means every browser and any
	// CDN re-fetched the stylesheet on each navigation.
	mux.Handle("GET /static/", cacheStatic(http.StripPrefix("/static/", http.FileServer(staticDir))))

	// Outermost after logging: a redirect should be logged, and nothing
	// downstream should see a request for a host this site does not own.
	return logRequests(s.canonicalHost(mux))
}

// handleHealth answers the platform's check. It touches the database on
// purpose: a process that is up but cannot read its own data is not healthy,
// and reporting otherwise keeps a broken release in service.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	var one int
	if err := s.db.QueryRow("SELECT 1").Scan(&one); err != nil {
		slog.Error("health check failed", "err", err)
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok"))
}

// logRequests records one line per request.
//
// Structured rather than printf: these end up in a log aggregator, where
// "find every 500 on /book" should be a field match and not a regex.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		level := slog.LevelInfo
		if rec.status >= 500 {
			level = slog.LevelError
		}
		slog.Log(r.Context(), level, "request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"ms", time.Since(started).Milliseconds(),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

/* ------------------------------------------------------------- queries */

// tenant reads the single business this deployment serves.
//
// Single-tenant-per-deployment despite the table: a clone runs one school,
// and treating it as multi-tenant would invite assumptions the rest of the
// app does not hold.
func (s *Server) tenant() (id, name, timezone string, err error) {
	err = s.db.QueryRow("SELECT id, name, timezone FROM tenants LIMIT 1").
		Scan(&id, &name, &timezone)
	if timezone == "" {
		timezone = domain.DefaultTimezone
	}
	return
}

// bookableInstructors lists staff a customer may book.
//
// Deactivated staff are excluded everywhere they could be chosen. Their rows
// stay — bookings and the refund log reference them, and "who taught this
// lesson" has to remain answerable — but they must not appear here.
func (s *Server) bookableInstructors(tenantID string) ([]instructorView, error) {
	rows, err := s.db.Query(`
		SELECT id, name, hourly_rate, COALESCE(transmissions, '') FROM instructors
		WHERE tenant_id = ? AND takes_bookings = 1 AND deactivated_at IS NULL
		ORDER BY role DESC, created_at`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []instructorView
	for rows.Next() {
		var i instructorView
		if err := rows.Scan(&i.ID, &i.Name, &i.HourlyRate, &i.Transmissions); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// loadAvailability fetches everything the slot engine needs for a date
// range in one pass.
//
// One load, then pure functions in memory: the calendar asks about ~30 days
// at a time, and a query per day would be 30 round trips to answer one page.
func (s *Server) loadAvailability(tenantID, instructorID, from, to string) (domain.Availability, error) {
	a := domain.Availability{Blocked: map[string]bool{}}

	rows, err := s.db.Query(`
		SELECT day_of_week, start_time, end_time, slot_minutes,
		       coalesce(break_start, ''), coalesce(break_end, '')
		FROM availability_templates
		WHERE tenant_id = ? AND instructor_id = ?`, tenantID, instructorID)
	if err != nil {
		return a, err
	}
	for rows.Next() {
		var t domain.Template
		if err := rows.Scan(&t.DayOfWeek, &t.StartTime, &t.EndTime, &t.SlotMinutes,
			&t.BreakStart, &t.BreakEnd); err != nil {
			rows.Close()
			return a, err
		}
		a.Templates = append(a.Templates, t)
	}
	rows.Close()

	// A NULL start or end means the whole day is off; both set means only
	// part of it. Anything reading this table has to handle the NULL case,
	// or a dentist appointment silently wipes the day.
	rows, err = s.db.Query(`
		SELECT date, start_time, end_time FROM blocked_dates
		WHERE tenant_id = ? AND instructor_id = ? AND date BETWEEN ? AND ?`,
		tenantID, instructorID, from, to)
	if err != nil {
		return a, err
	}
	for rows.Next() {
		var date string
		var start, end sql.NullString
		if err := rows.Scan(&date, &start, &end); err != nil {
			rows.Close()
			return a, err
		}
		if !start.Valid || !end.Valid || start.String == "" || end.String == "" {
			a.Blocked[date] = true
			continue
		}
		a.PartialBlocks = append(a.PartialBlocks,
			domain.PartialBlock{Date: date, StartTime: start.String, EndTime: end.String})
	}
	rows.Close()

	rows, err = s.db.Query(`
		SELECT date, start_time, end_time, slot_minutes
		FROM extra_availability
		WHERE tenant_id = ? AND instructor_id = ? AND date BETWEEN ? AND ?`,
		tenantID, instructorID, from, to)
	if err != nil {
		return a, err
	}
	for rows.Next() {
		var e domain.Extra
		if err := rows.Scan(&e.Date, &e.StartTime, &e.EndTime, &e.SlotMinutes); err != nil {
			rows.Close()
			return a, err
		}
		a.Extras = append(a.Extras, e)
	}
	rows.Close()

	rows, err = s.db.Query(`
		SELECT start_time, end_time FROM bookings
		WHERE instructor_id = ? AND status = 'confirmed'
		  AND start_time >= ? AND start_time <= ?`,
		instructorID, from, to+"T23:59")
	if err != nil {
		return a, err
	}
	for rows.Next() {
		var b domain.Span
		if err := rows.Scan(&b.StartTime, &b.EndTime); err != nil {
			rows.Close()
			return a, err
		}
		a.Booked = append(a.Booked, b)
	}
	rows.Close()

	rows, err = s.db.Query(`
		SELECT start_time, end_time FROM external_busy
		WHERE instructor_id = ? AND end_time >= ? AND start_time <= ?`,
		instructorID, from, to+"T23:59")
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var b domain.Span
		if err := rows.Scan(&b.StartTime, &b.EndTime); err != nil {
			return a, err
		}
		a.External = append(a.External, b)
	}
	return a, rows.Err()
}
