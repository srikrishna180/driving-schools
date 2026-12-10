package web

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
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
	out := make([]packageResponse, 0, len(s.cfg.Packages))
	for _, p := range s.cfg.Packages {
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
	tiers := append([]domain.FeeTier(nil), s.cfg.CancellationTiers...)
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
		"noticeWindow": domain.NoticeWindow(domain.CancellationPolicy{Tiers: s.cfg.CancellationTiers}),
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
	services := make([]serviceResponse, 0, len(s.cfg.Services))
	for _, svc := range s.cfg.Services {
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
	if _, ok := s.cfg.ServiceByMinutes(minutes); !ok {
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
}
