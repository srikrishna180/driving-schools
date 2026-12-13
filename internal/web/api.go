package web

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/guest"
	"github.com/srikrishna180/driving-schools/internal/marketing"
)

// The JSON API.
//
// This is the contract the React front end is written against. It is served
// by the same binary and the same session cookie as the HTML, which is
// deliberate: the browser reaches both through one origin (Vercel rewrites
// /api/* through to this app), so there is no CORS, no cross-site cookie,
// and no second place for a price or a slug to be decided.
//
// Rules, which are the same ones the HTML handlers follow:
//
//   - A price is never read from the request. The caller says which lesson;
//     the amount is derived here.
//   - Someone else's record answers 404, never 403, so the response cannot
//     be used to discover which ids exist.
//   - Money and identity come from the session, never the body.

// apiError is the one shape every failure takes, so the client has a single
// branch to write rather than one per endpoint.
type apiError struct {
	Error string `json:"error"`
	// Field names the input at fault, when one is.
	Field string `json:"field,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// Responses carry a session's data or a live slot list; neither should
	// sit in a shared cache.
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("writing json", "err", err)
	}
}

func apiFail(w http.ResponseWriter, status int, msg string, field ...string) {
	e := apiError{Error: msg}
	if len(field) > 0 {
		e.Field = field[0]
	}
	writeJSON(w, status, e)
}

// --- the public site's content -------------------------------------------

type siteResponse struct {
	Name        string                 `json:"name"`
	Tagline     string                 `json:"tagline"`
	Description string                 `json:"description"`
	Phone       string                 `json:"phone"`
	PhoneDigits string                 `json:"phoneDigits"`
	Email       string                 `json:"email"`
	Suburb      string                 `json:"suburb"`
	Region      string                 `json:"region"`
	Facebook    string                 `json:"facebook"`
	YouTube     string                 `json:"youtube"`
	Timezone    string                 `json:"timezone"`
	Hero        heroResponse           `json:"hero"`
	Features    []marketing.Feature    `json:"features"`
	Services    []marketing.Service    `json:"services"`
	Instructors []marketing.Instructor `json:"instructors"`
	Hours       []marketing.Hour       `json:"hours"`
	Suburbs     []string               `json:"suburbs"`
	Rating      float64                `json:"rating"`
	Reviews     int                    `json:"reviews"`
}

type heroResponse struct {
	Kicker string `json:"kicker"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Image  string `json:"image"`
	Video  string `json:"video"`
}

// handleAPISite is everything the brochure needs in one call.
//
// One request rather than one per section: these pages are the first thing
// a visitor sees, and a waterfall of six fetches is how a server-rendered
// page ends up slower than the HTML it replaced.
func (s *Server) handleAPISite(w http.ResponseWriter, r *http.Request) {
	c := s.content
	_, _, tz, _ := s.tenant()
	writeJSON(w, http.StatusOK, siteResponse{
		Name: c.Name, Tagline: c.Tagline, Description: c.Description,
		Phone: c.Phone, PhoneDigits: c.PhoneDigits, Email: c.Email,
		Suburb: c.Suburb, Region: c.Region,
		Facebook: c.Facebook, YouTube: c.YouTube, Timezone: tz,
		Hero: heroResponse{
			Kicker: c.HeroKicker, Title: c.HeroTitle, Body: c.HeroBody,
			Image: c.HeroImage(), Video: c.HeroVideoID,
		},
		Features: c.Features, Services: c.Services,
		Instructors: c.Instructors, Hours: c.Hours, Suburbs: c.Suburbs,
		Rating: c.Rating(), Reviews: c.Reviews(),
	})
}

func (s *Server) handleAPITestimonials(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.content.Testimonials)
}

func (s *Server) handleAPIVideos(w http.ResponseWriter, r *http.Request) {
	type video struct {
		marketing.Video
		Thumb string `json:"thumb"`
		Watch string `json:"watch"`
	}
	out := make([]video, 0, len(s.content.Videos))
	for _, v := range s.content.Videos {
		out = append(out, video{Video: v, Thumb: v.Thumb(), Watch: v.Watch()})
	}
	writeJSON(w, http.StatusOK, out)
}

type packageResponse struct {
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Price       float64  `json:"price"`
	CreditValue float64  `json:"creditValue"`
	Saving      float64  `json:"saving"`
	Blurb       string   `json:"blurb"`
	Includes    []string `json:"includes"`
	Note        string   `json:"note,omitempty"`
}

func (s *Server) handleAPIPackages(w http.ResponseWriter, r *http.Request) {
	out := make([]packageResponse, 0, len(s.school().Packages))
	for _, p := range s.school().Packages {
		out = append(out, packageResponse{
			Slug: p.Slug, Name: p.Name, Price: p.Price,
			CreditValue: p.CreditValue, Saving: p.Saving(),
			Blurb: p.Blurb, Includes: p.Includes, Note: p.Note,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAPITerms publishes the cancellation scale.
//
// The terms page is rendered from this, the same values CancellationFee
// reads — which is the whole point. Written as prose in the front end, it
// would drift from what is charged, which is the defect this replaced.
func (s *Server) handleAPITerms(w http.ResponseWriter, r *http.Request) {
	type tier struct {
		WithinHours float64 `json:"withinHours"`
		Fee         string  `json:"fee"`
	}
	tiers := append([]domain.FeeTier(nil), s.school().CancellationTiers...)
	for i := range tiers {
		for j := i + 1; j < len(tiers); j++ {
			if tiers[j].WithinHours > tiers[i].WithinHours {
				tiers[i], tiers[j] = tiers[j], tiers[i]
			}
		}
	}
	out := make([]tier, 0, len(tiers))
	for _, t := range tiers {
		out = append(out, tier{t.WithinHours, domain.FormatFee(t.FeeType, t.FeeValue)})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"noticeWindow": domain.NoticeWindow(domain.CancellationPolicy{Tiers: s.school().CancellationTiers}),
		"tiers":        out,
	})
}

// handleAPILessonPrices is the published price list.
//
// Derived from the live instructor rates, which differ — so a price the
// cheapest instructor charges is marked "from" rather than stated flat.
// The React site printing one number would be the published-price bug in
// a new place.
func (s *Server) handleAPILessonPrices(w http.ResponseWriter, r *http.Request) {
	type price struct {
		Name  string  `json:"name"`
		Price float64 `json:"price"`
		From  bool    `json:"from"`
	}
	rows := s.lessonPrices()
	out := make([]price, 0, len(rows))
	for _, p := range rows {
		out = append(out, price{p.Name, p.Price, p.From})
	}
	writeJSON(w, http.StatusOK, out)
}

// --- booking --------------------------------------------------------------

type bookingOptionsResponse struct {
	Timezone    string            `json:"timezone"`
	Instructors []instructorView  `json:"instructors"`
	Services    []serviceResponse `json:"services"`
}

type serviceResponse struct {
	Name    string  `json:"name"`
	Minutes int     `json:"minutes"`
	Price   float64 `json:"price"`
}

func (s *Server) handleAPIBookingOptions(w http.ResponseWriter, r *http.Request) {
	tenantID, _, tz, err := s.tenant()
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load the booking options.")
		return
	}
	people, err := s.bookableInstructors(tenantID)
	if err != nil || len(people) == 0 {
		apiFail(w, http.StatusServiceUnavailable, "Nobody is taking bookings right now.")
		return
	}

	// Priced against the instructor asked about, because rates differ.
	rate := people[0].HourlyRate
	if want := r.URL.Query().Get("instructor"); want != "" {
		for _, p := range people {
			if p.ID == want {
				rate = p.HourlyRate
			}
		}
	}
	services := make([]serviceResponse, 0, len(s.school().Services))
	for _, svc := range s.school().Services {
		services = append(services, serviceResponse{
			Name: svc.Name, Minutes: svc.Minutes,
			Price: config.PriceForService(svc, rate),
		})
	}
	writeJSON(w, http.StatusOK, bookingOptionsResponse{tz, people, services})
}

// handleAPIAvailability returns the month grid and a day's free times.
//
// The same calendarFor the HTML uses, so the five factors that decide a
// slot — the working window, a booking, time off, a break, extra hours —
// are honoured once. A second implementation is how staff were once
// offered slots in the middle of an instructor's lunch.
func (s *Server) handleAPIAvailability(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tenantID, _, tz, err := s.tenant()
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load availability.")
		return
	}

	instructorID := q.Get("instructor")
	if instructorID == "" {
		apiFail(w, http.StatusBadRequest, "Which instructor?", "instructor")
		return
	}
	minutes, _ := strconv.Atoi(q.Get("minutes"))
	if _, ok := s.school().ServiceByMinutes(minutes); !ok {
		apiFail(w, http.StatusBadRequest, "That isn't a lesson length we sell.", "minutes")
		return
	}

	cal, err := s.calendarFor(tenantID, instructorID, minutes,
		q.Get("month"), q.Get("date"), s.now(), tz)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load availability.")
		return
	}
	writeJSON(w, http.StatusOK, cal)
}

// --- who is asking --------------------------------------------------------

type viewerResponse struct {
	SignedIn bool   `json:"signedIn"`
	Name     string `json:"name,omitempty"`
	Email    string `json:"email,omitempty"`
	// Role is "owner", "instructor" or "customer".
	Role   string  `json:"role,omitempty"`
	Credit float64 `json:"credit,omitempty"`
}

// handleAPIViewer is what the navigation asks on every page.
//
// Cheap and cacheable-by-nobody. The React shell renders from this, which
// is the one thing the old marketing site got wrong: it showed neither
// "Log in" nor "My account" until a cross-origin request came back.
func (s *Server) handleAPIViewer(w http.ResponseWriter, r *http.Request) {
	user, err := s.sessions.FromRequest(r)
	if err != nil {
		writeJSON(w, http.StatusOK, viewerResponse{SignedIn: false})
		return
	}

	v := viewerResponse{SignedIn: true, Name: user.Name, Email: user.Email, Role: "customer"}

	var role string
	switch err := s.db.QueryRow(`SELECT role FROM instructors
	                             WHERE user_id = ? AND deactivated_at IS NULL`,
		user.ID).Scan(&role); {
	case err == nil:
		v.Role = role
	default:
		s.db.QueryRow(`SELECT COALESCE(sum(amount), 0) FROM account_credits
		               WHERE client_id = (SELECT id FROM clients WHERE user_id = ?)`,
			user.ID).Scan(&v.Credit)
	}
	writeJSON(w, http.StatusOK, v)
}

// handleAPIContact delivers an enquiry to the business.
//
// Rate limited by caller, not by the address typed: the mail always goes
// to the same inbox, so limiting by a submitted field would let anyone
// flood it by varying one.
func (s *Server) handleAPIContact(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string `json:"name"`
		Email   string `json:"email"`
		Phone   string `json:"phone"`
		Subject string `json:"subject"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		apiFail(w, http.StatusBadRequest, "That message could not be read.")
		return
	}

	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.TrimSpace(in.Email)
	in.Message = strings.TrimSpace(in.Message)

	switch {
	case in.Name == "":
		apiFail(w, http.StatusBadRequest, "Please give your name.", "name")
		return
	case in.Email == "" || !strings.Contains(in.Email, "@"):
		apiFail(w, http.StatusBadRequest, "That email address doesn't look right.", "email")
		return
	case in.Message == "":
		apiFail(w, http.StatusBadRequest, "Please write a message.", "message")
		return
	}

	if !s.contactLimiter.allow(clientIP(r), s.now()) {
		apiFail(w, http.StatusTooManyRequests,
			"That's a lot of messages. Please try again in a few minutes, or call us.")
		return
	}

	body := "New enquiry from the website.\n\n" +
		"Name:    " + in.Name + "\n" +
		"Email:   " + in.Email + "\n" +
		"Phone:   " + in.Phone + "\n" +
		"Subject: " + in.Subject + "\n\n" + in.Message + "\n"

	// Detached and never fatal: an enquiry that failed to send is not
	// worth an error page the visitor can do nothing about.
	s.mail.Send(detach(r), email.Message{
		To:      s.content.Email,
		Subject: "Website enquiry: " + in.Subject + " (" + in.Name + ")",
		Body:    body,
	})

	writeJSON(w, http.StatusOK, map[string]string{"sentTo": in.Email})
}

// handleAPIBookingStatus reports whether a payment has landed as a booking.
//
// Resolved from the payment_intent Stripe appends to its return, which is
// known only to whoever completed the payment — that is what lets a guest
// with no session see their own confirmation, and it is the same id the
// webhook fulfils against, so the page and the fulfilment cannot describe
// different bookings.
func (s *Server) handleAPIBookingStatus(w http.ResponseWriter, r *http.Request) {
	type found struct {
		Found      bool   `json:"found"`
		BookingID  string `json:"bookingId,omitempty"`
		StartTime  string `json:"startTime,omitempty"`
		Instructor string `json:"instructor,omitempty"`
	}

	var out found
	if intent := r.URL.Query().Get("payment_intent"); intent != "" {
		err := s.db.QueryRow(`
			SELECT b.id, b.start_time, COALESCE(i.name, '')
			FROM bookings b
			LEFT JOIN instructors i ON i.id = b.instructor_id
			WHERE b.stripe_payment_intent_id = ?
			   OR b.balance_payment_intent_id = ?`, intent, intent,
		).Scan(&out.BookingID, &out.StartTime, &out.Instructor)
		out.Found = err == nil
	}

	// A signed-in customer following their own link, scoped to their own
	// client row so an id from elsewhere resolves to nothing.
	if !out.Found {
		if user, err := s.sessions.FromRequest(r); err == nil {
			if id := r.URL.Query().Get("booking"); id != "" {
				e := s.db.QueryRow(`
					SELECT b.id, b.start_time, COALESCE(i.name, '')
					FROM bookings b
					JOIN clients c ON c.id = b.client_id
					LEFT JOIN instructors i ON i.id = b.instructor_id
					WHERE b.id = ? AND c.user_id = ?`, id, user.ID,
				).Scan(&out.BookingID, &out.StartTime, &out.Instructor)
				out.Found = e == nil
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// --- routing --------------------------------------------------------------

// apiRoutes registers the JSON API.
//
// Mounted alongside the HTML rather than replacing it: the server-rendered
// site keeps serving customers while the React front end is built against
// this, and the switch is a DNS change rather than a big-bang deploy.
func (s *Server) apiRoutes(mux *http.ServeMux) {
	get := func(path string, h http.HandlerFunc) {
		mux.HandleFunc("GET /api/v1"+path, h)
	}

	get("/site", s.handleAPISite)
	get("/testimonials", s.handleAPITestimonials)
	get("/videos", s.handleAPIVideos)
	get("/packages", s.handleAPIPackages)
	get("/terms", s.handleAPITerms)
	get("/lesson-prices", s.handleAPILessonPrices)
	get("/booking-options", s.handleAPIBookingOptions)
	get("/availability", s.handleAPIAvailability)
	get("/viewer", s.handleAPIViewer)

	mux.HandleFunc("POST /api/v1/contact", s.handleAPIContact)

	get("/quote", s.handleAPIQuote)
	get("/booking-status", s.handleAPIBookingStatus)
	mux.HandleFunc("POST /api/v1/checkout", s.handleAPICheckout)

	mux.HandleFunc("POST /api/v1/login", s.handleAPILogin)
	mux.HandleFunc("POST /api/v1/logout", s.handleAPILogout)

	s.staffAPIRoutes(mux)
	mux.HandleFunc("POST /api/v1/staff/bookings/{id}/action",
		s.requireStaff(s.handleAPIStaffAction))

	get("/my-bookings", s.handleAPIMyBookings)
	get("/my-credit", s.handleAPICredit)
	mux.HandleFunc("POST /api/v1/my-bookings/{id}/cancel", s.handleAPICancelMine)
}

// --- checkout -------------------------------------------------------------

type quoteResponse struct {
	InstructorID   string  `json:"instructorId"`
	InstructorName string  `json:"instructorName"`
	Minutes        int     `json:"minutes"`
	Start          string  `json:"start"`
	End            string  `json:"end"`
	Price          float64 `json:"price"`
	NeedsAddress   bool    `json:"needsAddress"`
	SignedIn       bool    `json:"signedIn"`
	Credit         float64 `json:"credit"`
	CreditToUse    float64 `json:"creditToUse"`
	DueNow         float64 `json:"dueNow"`
	SavedDetails   bool    `json:"savedDetails"`
	Name           string  `json:"name,omitempty"`
	Email          string  `json:"email,omitempty"`
	Phone          string  `json:"phone,omitempty"`
	Address        string  `json:"address,omitempty"`
	PublishableKey string  `json:"publishableKey,omitempty"`
}

// handleAPIQuote prices one slot.
//
// The price is derived here from the service and the instructor's rate —
// never read from the request. The caller says which lesson; the amount is
// this server's business. A hidden price field was exploitable in the
// original app and the rule has not changed because the client is React.
func (s *Server) handleAPIQuote(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildConfirmView(r)
	if err != nil {
		apiFail(w, http.StatusBadRequest, "That booking link isn't valid any more.")
		return
	}
	writeJSON(w, http.StatusOK, quoteResponse{
		InstructorID: view.InstructorID, InstructorName: view.InstructorName,
		Minutes: view.Minutes, Start: view.Start, End: view.End,
		Price: view.Price, NeedsAddress: view.NeedsAddress,
		SignedIn: view.SignedIn, Credit: view.Credit,
		CreditToUse: view.CreditToUse, DueNow: view.DueNow,
		SavedDetails: view.SavedDetails,
		Name:         view.Name, Email: view.Email,
		Phone: view.Phone, Address: view.Address,
		PublishableKey: s.stripeKey,
	})
}

// handleAPICheckout takes the booking.
//
// Two outcomes, and the client branches on which field came back:
//
//   - "bookingId": credit covered the whole price and it is booked. No
//     card form for $0.00 — that is how someone abandons a booking they
//     had already paid for.
//   - "clientSecret": Stripe is open for the remainder. Fulfilment is the
//     webhook's job, not this response's; a customer who closes the tab
//     must still get their lesson.
func (s *Server) handleAPICheckout(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildConfirmView(r)
	if err != nil {
		apiFail(w, http.StatusBadRequest, "That booking link isn't valid any more.")
		return
	}

	var in struct {
		Name    string `json:"name"`
		Email   string `json:"email"`
		Phone   string `json:"phone"`
		Address string `json:"address"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in)

	details, err := guest.ParseDetails(in.Name, in.Email, in.Phone, in.Address)
	if err != nil {
		apiFail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if view.NeedsAddress && details.Address == "" {
		apiFail(w, http.StatusUnprocessableEntity,
			"We need to know where to collect you.", "address")
		return
	}

	// Checked before taking money. The insert re-checks inside its own
	// transaction; this is to avoid charging for a slot that went while
	// they were typing.
	if !s.slotIsFree(view.InstructorID, view.Start, view.End) {
		apiFail(w, http.StatusConflict, "Sorry — that time was just taken. Please pick another.")
		return
	}

	if view.SignedIn && view.DueNow <= 0 {
		id, err := s.bookWithCreditJSON(r, view, details)
		if err != nil {
			apiFail(w, http.StatusConflict, "Sorry — that time was just taken. Please pick another.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"bookingId": id})
		return
	}

	if s.stripe == nil {
		apiFail(w, http.StatusServiceUnavailable,
			"Card payment isn't available right now. Please call us to book.")
		return
	}

	intent, err := s.stripe.CreateIntent(r.Context(), view.DueNow, s.cfg.Currency,
		map[string]string{
			// Carried by Stripe rather than a session: the webhook arrives
			// from their servers with no cookie attached.
			"instructorId": view.InstructorID,
			"startTime":    view.Start,
			"endTime":      view.End,
			"minutes":      strconv.Itoa(view.Minutes),
			"guestName":    details.Name,
			"guestEmail":   details.Email,
			"guestPhone":   details.Phone,
			"address":      details.Address,
			"clientId":     view.ClientID,
			"creditUsed":   strconv.FormatFloat(view.CreditToUse, 'f', 2, 64),
		})
	if err != nil {
		slog.Error("could not open a payment", "err", err)
		apiFail(w, http.StatusBadGateway, "We couldn't start the payment. Please try again.")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"clientSecret":   intent.ClientSecret,
		"publishableKey": s.stripeKey,
	})
}

// --- sign in --------------------------------------------------------------

// handleAPILogin authenticates and sets the session cookie.
//
// The cookie is set on this response and the front end forwards it to the
// browser, so it lands on the origin the visitor is actually on. Every
// property of the HTML sign-in holds here: one message whether the address
// is unknown or the password wrong, a hash computed even for an unknown
// address so the timing does not reveal which, and the per-address limit.
func (s *Server) handleAPILogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in)

	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" || in.Password == "" {
		apiFail(w, http.StatusBadRequest, "Enter your email address and password.")
		return
	}

	if !s.loginLimiter.allow(email, s.now()) {
		apiFail(w, http.StatusTooManyRequests,
			"Too many attempts. Please wait a minute and try again.")
		return
	}

	// Deliberately identical whether the address is unknown or the
	// password is wrong: saying which turns this into a way to discover
	// who has an account.
	const wrong = "That email or password isn't right."

	var userID, stored string
	err := s.db.QueryRow(`
		SELECT u.id, a.password
		FROM user u JOIN account a ON a.user_id = u.id
		WHERE lower(u.email) = ? AND a.provider_id = 'credential'
		  AND a.password IS NOT NULL`, email,
	).Scan(&userID, &stored)

	if errors.Is(err, sql.ErrNoRows) {
		// Hashed anyway, against a throwaway. Returning early for an
		// unknown address is measurably faster, and that difference is an
		// account-existence oracle on its own.
		auth.VerifyPassword("0000000000000000000000000000000f:"+strings.Repeat("0", 128), in.Password)
		apiFail(w, http.StatusUnauthorized, wrong)
		return
	}
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't sign you in just now.")
		return
	}
	if !auth.VerifyPassword(stored, in.Password) {
		apiFail(w, http.StatusUnauthorized, wrong)
		return
	}

	if err := s.sessions.Create(w, userID); err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't start your session.")
		return
	}
	s.loginLimiter.reset(email)

	// Where to land is the client's decision; this reports who they are.
	var role string
	if e := s.db.QueryRow(`SELECT role FROM instructors
	                       WHERE user_id = ? AND deactivated_at IS NULL`, userID).Scan(&role); e != nil {
		role = "customer"
	}
	writeJSON(w, http.StatusOK, map[string]string{"role": role})
}

func (s *Server) handleAPILogout(w http.ResponseWriter, r *http.Request) {
	s.sessions.Destroy(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"signedOut": true})
}

// --- a customer's own account --------------------------------------------

type myBookingsResponse struct {
	Credit   float64        `json:"credit"`
	Policy   string         `json:"policy"`
	Upcoming []myBookingRow `json:"upcoming"`
	Past     []myBookingRow `json:"past"`
}

type myBookingRow struct {
	ID        string  `json:"id"`
	StartTime string  `json:"startTime"`
	Price     float64 `json:"price"`
	Status    string  `json:"status"`
	Address   string  `json:"address,omitempty"`
	CanCancel bool    `json:"canCancel"`
}

// handleAPIMyBookings is a customer's own lessons.
//
// Scoped to their client row. Someone else's booking is not "forbidden"
// here, it simply is not in the result — which is the same reason the
// detail endpoints answer 404 rather than 403.
func (s *Server) handleAPIMyBookings(w http.ResponseWriter, r *http.Request) {
	c, ok := s.customer(r)
	if !ok {
		apiFail(w, http.StatusUnauthorized, "Sign in to see your lessons.")
		return
	}
	_, _, tz, _ := s.tenant()

	policy, _, err := booking.LoadPolicy(s.db, c.TenantID, s.school().CancellationTiers)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load your lessons.")
		return
	}

	// Initialised, not left nil. A nil slice marshals to JSON null, and
	// an API that answers null for "no rows" makes every client defend
	// against it — the first one that forgot crashed on .length.
	out := myBookingsResponse{
		Policy:   domain.DescribePolicy(policy),
		Upcoming: []myBookingRow{},
		Past:     []myBookingRow{},
	}
	s.db.QueryRow(`SELECT COALESCE(sum(amount), 0) FROM account_credits
	               WHERE client_id = ?`, c.ClientID).Scan(&out.Credit)

	rows, err := s.db.Query(`
		SELECT b.id, b.start_time, b.price, b.status, COALESCE(b.service_address, '')
		FROM bookings b WHERE b.client_id = ?
		ORDER BY b.start_time DESC`, c.ClientID)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load your lessons.")
		return
	}
	defer rows.Close()

	now := s.now()
	for rows.Next() {
		var b myBookingRow
		if err := rows.Scan(&b.ID, &b.StartTime, &b.Price, &b.Status, &b.Address); err != nil {
			continue
		}
		future := !domain.IsPast(b.StartTime, tz, now)
		if b.Status == "confirmed" && future {
			b.CanCancel = true
			out.Upcoming = append(out.Upcoming, b)
		} else {
			out.Past = append(out.Past, b)
		}
	}
	// Upcoming reads best soonest-first; history newest-first.
	for i, j := 0, len(out.Upcoming)-1; i < j; i, j = i+1, j-1 {
		out.Upcoming[i], out.Upcoming[j] = out.Upcoming[j], out.Upcoming[i]
	}
	writeJSON(w, http.StatusOK, out)
}

type creditEntryResponse struct {
	Amount    float64 `json:"amount"`
	Note      string  `json:"note"`
	NonCash   bool    `json:"nonCash"`
	CreatedAt string  `json:"createdAt"`
	Running   float64 `json:"running"`
}

// handleAPICredit is the ledger behind the balance.
//
// Credits are a ledger, not a balance column: debits are negative, so the
// balance is a plain SUM and this list is what explains it.
func (s *Server) handleAPICredit(w http.ResponseWriter, r *http.Request) {
	c, ok := s.customer(r)
	if !ok {
		apiFail(w, http.StatusUnauthorized, "Sign in to see your credit.")
		return
	}

	rows, err := s.db.Query(`
		SELECT amount, COALESCE(note, ''), COALESCE(non_cash, 0), COALESCE(created_at, '')
		FROM account_credits WHERE client_id = ?
		ORDER BY created_at ASC, rowid ASC`, c.ClientID)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load your credit.")
		return
	}
	defer rows.Close()

	entries := []creditEntryResponse{}
	running := 0.0
	for rows.Next() {
		var e creditEntryResponse
		if err := rows.Scan(&e.Amount, &e.Note, &e.NonCash, &e.CreatedAt); err != nil {
			continue
		}
		// Accumulated oldest-first so each line shows the balance as it
		// stood then, which is what makes the list explain the total.
		running = round2(running + e.Amount)
		e.Running = running
		entries = append(entries, e)
	}
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}

	writeJSON(w, http.StatusOK, map[string]any{"balance": running, "entries": entries})
}

// handleAPICancelMine cancels a customer's own booking.
func (s *Server) handleAPICancelMine(w http.ResponseWriter, r *http.Request) {
	c, ok := s.customer(r)
	if !ok {
		apiFail(w, http.StatusUnauthorized, "Sign in first.")
		return
	}
	_, _, tz, _ := s.tenant()

	// Scoped to their own client row before anything is cancelled.
	var owned int
	s.db.QueryRow(`SELECT count(*) FROM bookings WHERE id = ? AND client_id = ?`,
		r.PathValue("id"), c.ClientID).Scan(&owned)
	if owned == 0 {
		apiFail(w, http.StatusNotFound, "That booking doesn't exist.")
		return
	}

	out, err := booking.CancelAsClient(s.db, r.PathValue("id"), s.now(), tz, s.school().CancellationTiers)
	if err != nil {
		apiFail(w, http.StatusConflict, err.Error())
		return
	}
	s.afterCancellation(r.Context(), r.PathValue("id"), out)
	writeJSON(w, http.StatusOK, map[string]float64{
		"credited": out.Credited, "fee": out.FeeAmount, "balance": out.NewBalance,
	})
}

// customer resolves the signed-in learner, if the caller is one.
func (s *Server) customer(r *http.Request) (Customer, bool) {
	user, err := s.sessions.FromRequest(r)
	if err != nil {
		return Customer{}, false
	}
	var c Customer
	c.User = user
	err = s.db.QueryRow(`SELECT id, tenant_id, COALESCE(phone,''), COALESCE(address,'')
	                     FROM clients WHERE user_id = ?`, user.ID).
		Scan(&c.ClientID, &c.TenantID, &c.Phone, &c.Address)
	return c, err == nil
}

// --- staff ----------------------------------------------------------------
//
// These reuse the same view builders the HTML handlers call, so the two
// front ends cannot answer differently about the same screen while both
// exist. The structs marshal with their Go field names; the client's types
// match that rather than the other way round, because renaming forty
// fields to look like JSON would be churn with a drift risk attached.

func (s *Server) handleAPIStaffDashboard(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, _, tz, _ := s.tenant()
	today := domain.TodayIn(tz, s.now())

	rows, err := s.listBookings(st, "", today, today)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load today's schedule.")
		return
	}
	if rows == nil {
		rows = []bookingRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"staff":      map[string]any{"name": st.Name, "role": st.Role, "isOwner": st.IsOwner()},
		"todayLabel": domain.FormatDateLong(today),
		"stats":      s.dashboardStats(st, today),
		"today":      rows,
	})
}

func (s *Server) handleAPIStaffBookings(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := s.listBookings(st, q, "", "")
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load the bookings.")
		return
	}
	if rows == nil {
		rows = []bookingRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"staff": map[string]any{"name": st.Name, "role": st.Role, "isOwner": st.IsOwner()},
		"query": q,
		"rows":  rows,
	})
}

func (s *Server) handleAPIStaffClients(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := s.listClients(st.TenantID, q)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load the client list.")
		return
	}
	if rows == nil {
		rows = []clientRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"query": q, "rows": rows})
}

func (s *Server) handleAPIStaffClientDetail(w http.ResponseWriter, r *http.Request) {
	view, status, err := s.buildClientDetail(r, r.PathValue("id"), "", "")
	if err != nil {
		apiFail(w, status, "That learner doesn't exist.")
		return
	}
	if view.Upcoming == nil {
		view.Upcoming = []clientLesson{}
	}
	if view.Past == nil {
		view.Past = []clientLesson{}
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAPIStaffActivity(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	rows, err := booking.RecentActivity(s.db, st.TenantID, 200)
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load the activity log.")
		return
	}
	if rows == nil {
		rows = []booking.Activity{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

func (s *Server) handleAPIStaffSettings(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildSettings(r, "", "")
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load settings.")
		return
	}
	if view.Team == nil {
		view.Team = []staffSetting{}
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAPIStaffAvailability(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildAvailabilityView(staffFrom(r), availabilityView{})
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load your hours.")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleAPIStaffTeam lists the team for the phone app.
//
// The web team page is gone — staff are managed on Settings now, and
// invitations with it — so this reads the same rows that page does.
// Owner-only, like the settings screen it mirrors.
func (s *Server) handleAPIStaffTeam(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildSettings(r, "", "")
	if err != nil {
		apiFail(w, http.StatusInternalServerError, "Couldn't load the team.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"team": view.Team})
}

// handleAPIStaffAction completes, no-shows or cancels a booking.
//
// Permission is checked in the service on every write, not by hiding a
// button: an instructor could otherwise post a colleague's booking id and
// cancel it, or mark it a no-show and charge the customer a fee.
func (s *Server) handleAPIStaffAction(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	var in struct {
		Intent string `json:"intent"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in)

	bookingID := r.PathValue("id")
	_, _, tz, _ := s.tenant()

	err := s.guard(st, bookingID, func() error {
		switch in.Intent {
		case "complete":
			_, e := s.db.Exec(`UPDATE bookings SET status = 'completed'
			                   WHERE id = ? AND tenant_id = ?`, bookingID, st.TenantID)
			return e
		case "no_show":
			out, e := booking.MarkNoShow(s.db, bookingID, s.now(), tz, s.school().CancellationTiers)
			if e == nil {
				s.afterCancellation(r.Context(), bookingID, out)
			}
			return e
		case "cancel_school":
			out, e := booking.CancelAsSchool(s.db, bookingID, actorFor(st), "", s.now(), tz,
				s.school().CancellationTiers)
			if e == nil {
				s.afterCancellation(r.Context(), bookingID, out)
			}
			return e
		default:
			return errors.New("unknown action")
		}
	})
	if err != nil {
		apiFail(w, http.StatusConflict, err.Error())
		return
	}

	booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
		"booking."+in.Intent, in.Intent+" by "+st.Name, "booking", bookingID, s.now())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// staffAPIRoutes mounts the staff endpoints behind the same guards the
// HTML uses. requireOwner answers 404 rather than 403: an instructor has
// no business knowing the page exists.
func (s *Server) staffAPIRoutes(mux *http.ServeMux) {
	staff := func(path string, h http.HandlerFunc) {
		mux.HandleFunc("GET /api/v1/staff"+path, s.requireStaff(h))
	}
	owner := func(path string, h http.HandlerFunc) {
		mux.HandleFunc("GET /api/v1/staff"+path, s.requireOwner(h))
	}

	staff("/dashboard", s.handleAPIStaffDashboard)
	staff("/bookings", s.handleAPIStaffBookings)
	staff("/availability", s.handleAPIStaffAvailability)
	owner("/clients", s.handleAPIStaffClients)
	owner("/clients/{id}", s.handleAPIStaffClientDetail)
	owner("/activity", s.handleAPIStaffActivity)
	owner("/team", s.handleAPIStaffTeam)
	owner("/settings", s.handleAPIStaffSettings)
}
