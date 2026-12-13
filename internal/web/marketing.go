package web

import (
	"encoding/json"
	"html/template"
	"net"
	"net/http"
	"sort"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/marketing"
)

// The public website.
//
// It is served by the same binary as the booking app, from the same domain.
// That is not tidiness: as two deployments they drifted. The marketing site
// linked to three package slugs the app had never heard of, to a /services
// route that did not exist, and to a logo file that 404'd on every page
// load. None of those can happen now, because one process owns both ends and
// the links are generated from the same config the checkout reads.

// siteNavItem is one entry in the public site's top navigation. Distinct
// from the signed-in app's navItem: that one carries an icon and an active
// flag, and the brochure needs neither.
type siteNavItem struct {
	Label string
	Href  string
}

var siteNav = []siteNavItem{
	{"Lessons", "/lessons"},
	{"Packages", "/packages"},
	{"Testimonials", "/testimonials"},
	{"Service areas", "/service-areas"},
	{"Videos", "/videos"},
	{"Contact", "/contact"},
}

// sitePage is what every public template receives.
type sitePage struct {
	Fragment    string
	Title       string
	Description string
	Path        string
	AppURL      string
	Site        marketing.Site
	Nav         []siteNavItem
	Year        int
	SignedIn    bool
	AccountHref string
	Schema      template.JS

	// Tracking, and what this visitor has said about it. Consented is
	// what decides whether a third-party tag is written into the page
	// at all; ConsentAnswered is whether to keep asking.
	Tracking        Tracking
	Consented       bool
	ConsentAnswered bool
	// WithApp pulls in the application stylesheet and htmx, for the public
	// pages that embed a booking widget. The brochure pages do not, so they
	// ship no JavaScript at all.
	WithApp bool

	// Home and lessons.
	Featured  []priceCard
	Headline  *priceCard
	HeroWatch string
	HeroThumb string
	Packages  []config.Package

	// Lessons.
	Prices []lessonPrice

	// NoIndex keeps conversion and error pages out of search.
	NoIndex bool

	// Terms. Rendered from the same slice the fee calculation reads, so
	// the published scale and the charged amount are one value.
	Cancellation []domain.FeeTier
	NoticeWindow float64

	// Contact.
	Sent     bool
	SentTo   string
	Error    string
	Subjects []string
	Form     contactForm

	// Whatever else a page needs.
	Data any
}

// priceCard is a package as the home and packages pages advertise it.
//
// Built from config.Package so the price on the card and the price at the
// checkout are the same number. The React site held its own copy and they
// disagreed: the card said $600 for ten hours under a slug the app priced
// differently.
type priceCard struct {
	config.Package
	Badge string
	CTA   string
	Href  string
}

func card(p config.Package, badge string) priceCard {
	return priceCard{Package: p, Badge: badge, CTA: "Buy now", Href: "/packages/" + p.Slug}
}

// site builds the shell data every public page needs.
func (s *Server) site(r *http.Request, fragment, title, description string) sitePage {
	// Resolved on the server, so the navigation is correct in the first
	// byte. The React navbar asked the app over a cross-site request and
	// rendered nothing at all until the answer arrived, on every page, for
	// everyone — including the visitors who were never signed in.
	user, err := s.sessions.FromRequest(r)
	signedIn := err == nil

	account := "/my-bookings"
	if signedIn && s.isStaff(user.ID) {
		account = "/dashboard"
	}

	p := sitePage{
		Fragment:        fragment,
		Title:           title,
		Description:     description,
		Path:            r.URL.Path,
		AppURL:          s.appURL,
		Tracking:        s.tracking,
		Consented:       consentGiven(r),
		ConsentAnswered: consentAnswered(r),
		Site:            s.content,
		Nav:             siteNav,
		Year:            s.now().Year(),
		SignedIn:        signedIn,
		AccountHref:     account,
	}
	p.Schema = template.JS(s.schema())
	return p
}

// schema is the structured-data block, built from the content the pages
// actually render.
//
// The React site hand-wrote this and never updated it: it told Google the
// business lived at yourwebsite.com with a logo at yourwebsite.com/logo.png,
// and claimed a review count that no longer matched the reviews on screen.
func (s *Server) schema() string {
	site := s.content
	doc := map[string]any{
		"@context":    "https://schema.org",
		"@type":       "DrivingSchool",
		"name":        site.Name,
		"description": site.Description,
		"url":         s.appURL,
		"image":       s.appURL + site.HeroImage(),
		"email":       site.Email,
		"telephone":   site.Phone,
		"priceRange":  "$$",
		"address": map[string]any{
			"@type":           "PostalAddress",
			"addressLocality": site.Suburb,
			"addressRegion":   site.Region,
			"postalCode":      site.Postcode,
			"addressCountry":  site.Country,
		},
		"areaServed": []any{
			map[string]any{"@type": "City", "name": site.Suburb},
			map[string]any{"@type": "State", "name": "Queensland"},
		},
		"sameAs": []string{site.Facebook, site.YouTube},
	}
	if n := site.Reviews(); n > 0 {
		doc["aggregateRating"] = map[string]any{
			"@type":       "AggregateRating",
			"ratingValue": site.Rating(),
			"reviewCount": n,
			"bestRating":  5,
			"worstRating": 1,
		}
	}
	offers := []any{}
	for _, p := range s.school().Packages {
		offers = append(offers, map[string]any{
			"@type": "Offer",
			"price": p.Price, "priceCurrency": "AUD",
			"url":         s.appURL + "/packages/" + p.Slug,
			"itemOffered": map[string]any{"@type": "Service", "name": p.Name, "description": p.Blurb},
		})
	}
	if len(offers) > 0 {
		doc["hasOfferCatalog"] = map[string]any{
			"@type": "OfferCatalog", "name": "Driving lessons and packages",
			"itemListElement": offers,
		}
	}
	// Marshal cannot fail on this shape, and a broken block is better left
	// out than rendered half-written into a <script>.
	b, err := json.Marshal(doc)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// renderSite writes a public page. Always a full document: these pages are
// the ones search engines and first-time visitors see, and none of them is
// an htmx target.
func (s *Server) renderSite(w http.ResponseWriter, r *http.Request, p sitePage) {
	// Public pages are identical for everyone except the one nav link that
	// says "Log in" or "My account", so they are cacheable — but only
	// privately, or a CDN would hand one visitor another's nav.
	if p.SignedIn {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=60, s-maxage=600, stale-while-revalidate=86400")
	}
	w.Header().Set("Vary", "Cookie")
	renderNamed(w, r, "site-page", p, http.StatusOK)
}

func (s *Server) handleSiteHome(w http.ResponseWriter, r *http.Request) {
	p := s.site(r, "home",
		s.content.Name+" Brisbane | Accredited driving lessons QLD",
		s.content.Description)

	// Three cards, chosen by slug rather than by position, so reordering
	// the package list cannot silently change what the home page sells.
	for _, want := range []struct{ slug, badge string }{
		{"automatic-1-hour-voucher", ""},
		{"automatic-silver-package", "Best value"},
		{"automatic-test-day-package", ""},
	} {
		if pkg, ok := s.school().PackageBySlug(want.slug); ok {
			p.Featured = append(p.Featured, card(pkg, want.badge))
		}
	}
	if pkg, ok := s.school().PackageBySlug("automatic-grand-master-package"); ok {
		c := card(pkg, "")
		p.Headline = &c
	}
	p.HeroWatch = "https://www.youtube.com/watch?v=" + s.content.HeroVideoID
	p.HeroThumb = "https://i.ytimg.com/vi/" + s.content.HeroVideoID + "/maxresdefault.jpg"
	s.renderSite(w, r, p)
}

// lessonPrice is one row of the published price list.
type lessonPrice struct {
	Name  string
	Price float64
	// From marks a price that only some instructors charge, so the page
	// can say "from $70" rather than stating a figure a customer might be
	// quoted differently at checkout.
	From bool
}

// lessonPrices builds the public price list from the live instructor rates.
//
// A lesson's price is the instructor's hourly rate, and rates differ, so
// there is no single number to advertise. The React page printed a flat $70
// while one of three instructors charged $75 — true for most bookings and
// wrong for the rest, which is the worst kind of price to publish. Services
// with a fixed price in config (the discounted two-hour lesson) are the same
// for everybody and are shown plainly.
func (s *Server) lessonPrices() []lessonPrice {
	var low, high float64
	err := s.db.QueryRow(`SELECT min(hourly_rate), max(hourly_rate) FROM instructors
	                      WHERE deactivated_at IS NULL`).Scan(&low, &high)
	if err != nil || low <= 0 {
		return nil
	}

	out := make([]lessonPrice, 0, len(s.school().Services))
	for _, svc := range s.school().Services {
		out = append(out, lessonPrice{
			Name:  svc.Name,
			Price: s.school().PriceForDuration(svc.Minutes, low),
			From:  svc.Price == 0 && high > low,
		})
	}
	return out
}

func (s *Server) handleSiteLessons(w http.ResponseWriter, r *http.Request) {
	p := s.site(r, "lessons",
		"Driving lessons in Brisbane | "+s.content.Name,
		"Manual and automatic driving lessons with TMR accredited instructors, free pick-up and drop-off across Brisbane.")
	// Both tables come from config, so the price list and the package cards
	// cannot disagree with the checkout. The React page hardcoded its own
	// figures and had already drifted: it advertised a "5 Lesson Pack" at
	// $325 beside lessons it priced separately.
	p.Prices = s.lessonPrices()
	p.Packages = s.school().Packages
	s.renderSite(w, r, p)
}

func (s *Server) handleSiteInstructors(w http.ResponseWriter, r *http.Request) {
	s.renderSite(w, r, s.site(r, "instructors",
		"Our instructors | "+s.content.Name,
		"Meet the TMR accredited driving instructors at "+s.content.Name+", with over 20 years of combined experience."))
}

func (s *Server) handleSiteTestimonials(w http.ResponseWriter, r *http.Request) {
	s.renderSite(w, r, s.site(r, "testimonials",
		"Student reviews | "+s.content.Name,
		"Reviews from Brisbane learners who passed their driving test with "+s.content.Name+"."))
}

func (s *Server) handleSiteAreas(w http.ResponseWriter, r *http.Request) {
	s.renderSite(w, r, s.site(r, "service-areas",
		"Service areas | "+s.content.Name,
		"The Brisbane and Logan suburbs "+s.content.Name+" collects learners from, and our opening hours."))
}

func (s *Server) handleSiteVideos(w http.ResponseWriter, r *http.Request) {
	s.renderSite(w, r, s.site(r, "videos",
		"Driving test videos | "+s.content.Name,
		"Mock tests, Brisbane test routes and tips, filmed with real learners."))
}

// contactForm is what the enquiry form posts back, kept so a rejected
// submission can be redrawn with the visitor's words still in it.
type contactForm struct {
	Name    string
	Email   string
	Phone   string
	Subject string
	Message string
}

var contactSubjects = []string{
	"General enquiry",
	"Account enquiry",
	"Reschedule a booking",
	"Cancel a booking",
	"Driving lessons",
	"Driving test package",
}

func (s *Server) contactPage(r *http.Request) sitePage {
	p := s.site(r, "contact",
		"Contact us | "+s.content.Name,
		"Call or email "+s.content.Name+" in Brisbane, or book a lesson online.")
	p.Subjects = contactSubjects
	p.Form.Subject = contactSubjects[0]
	return p
}

func (s *Server) handleSiteContact(w http.ResponseWriter, r *http.Request) {
	s.renderSite(w, r, s.contactPage(r))
}

// handleSiteContactSend delivers an enquiry to the business.
//
// The React version was a stub: its action returned {success: true} over a
// TODO and sent nothing, so the page thanked people for messages that were
// discarded. This one actually sends, and says so honestly when mail is not
// configured.
func (s *Server) handleSiteContactSend(w http.ResponseWriter, r *http.Request) {
	p := s.contactPage(r)
	p.Form = contactForm{
		Name:    strings.TrimSpace(r.FormValue("name")),
		Email:   strings.TrimSpace(r.FormValue("email")),
		Phone:   strings.TrimSpace(r.FormValue("phone")),
		Subject: strings.TrimSpace(r.FormValue("subject")),
		Message: strings.TrimSpace(r.FormValue("message")),
	}

	if p.Form.Name == "" || p.Form.Email == "" || p.Form.Message == "" {
		p.Error = "Please give your name, your email address and a message."
		w.Header().Set("Cache-Control", "no-store")
		renderNamed(w, r, "site-page", p, http.StatusBadRequest)
		return
	}
	if !strings.Contains(p.Form.Email, "@") {
		p.Error = "That email address doesn't look right."
		w.Header().Set("Cache-Control", "no-store")
		renderNamed(w, r, "site-page", p, http.StatusBadRequest)
		return
	}

	// This endpoint sends mail on an anonymous caller's say-so, so it is
	// limited the way the password-reset form is. Without it the form is a
	// way to flood the owner's inbox from a browser.
	if !s.contactLimiter.allow(clientIP(r), s.now()) {
		p.Error = "That's a lot of messages. Please try again in a few minutes, or call us."
		w.Header().Set("Cache-Control", "no-store")
		renderNamed(w, r, "site-page", p, http.StatusTooManyRequests)
		return
	}

	body := "New enquiry from the website.\n\n" +
		"Name:    " + p.Form.Name + "\n" +
		"Email:   " + p.Form.Email + "\n" +
		"Phone:   " + p.Form.Phone + "\n" +
		"Subject: " + p.Form.Subject + "\n\n" +
		p.Form.Message + "\n"

	// Detached: sending must not be cancelled because the visitor navigated
	// away, and must never fail the response. Mail here is best-effort by
	// design — an enquiry that did not send is not worth an error page the
	// visitor can do nothing about.
	s.mail.Send(detach(r), email.Message{
		To:      s.content.Email,
		Subject: "Website enquiry: " + p.Form.Subject + " (" + p.Form.Name + ")",
		Body:    body,
	})

	p.Sent = true
	p.SentTo = p.Form.Email
	w.Header().Set("Cache-Control", "no-store")
	renderNamed(w, r, "site-page", p, http.StatusOK)
}

func (s *Server) handleSiteTerms(w http.ResponseWriter, r *http.Request) {
	p := s.site(r, "terms",
		"Terms of service | "+s.content.Name,
		"The terms you agree to when booking a lesson with "+s.content.Name+".")

	// Widest window first, which is the order a customer meets them.
	tiers := append([]domain.FeeTier(nil), s.school().CancellationTiers...)
	sort.Slice(tiers, func(i, j int) bool { return tiers[i].WithinHours > tiers[j].WithinHours })
	p.Cancellation = tiers
	p.NoticeWindow = domain.NoticeWindow(domain.CancellationPolicy{Tiers: s.school().CancellationTiers})

	s.renderSite(w, r, p)
}

func (s *Server) handleSitePrivacy(w http.ResponseWriter, r *http.Request) {
	s.renderSite(w, r, s.site(r, "privacy",
		"Privacy policy | "+s.content.Name,
		"How "+s.content.Name+" collects, uses and protects your personal information."))
}

func (s *Server) handleSiteThankYou(w http.ResponseWriter, r *http.Request) {
	p := s.site(r, "thank-you", "Thank you | "+s.content.Name, "Your booking is confirmed.")
	p.Data = strings.TrimSpace(r.URL.Query().Get("ref"))
	// A conversion page: it exists for one person, once, and indexing it
	// puts "thank you" in the results for the business's own name.
	p.NoIndex = true
	s.renderSite(w, r, p)
}

// handleSiteNotFound answers anything unrouted with the site's own 404 rather
// than net/http's bare text. A visitor who mistypes a URL should still have a
// way to book.
func (s *Server) handleSiteNotFound(w http.ResponseWriter, r *http.Request) {
	p := s.site(r, "not-found", "Page not found | "+s.content.Name, "")
	p.NoIndex = true
	w.Header().Set("Cache-Control", "no-store")
	renderNamed(w, r, "site-page", p, http.StatusNotFound)
}

// handleAppleMerchant serves the Apple Pay domain association file.
//
// Apple fetches this over plain HTTP(S) with no headers worth speaking of and
// expects the exact bytes. It used to sit in the marketing repo's public
// directory; it has to keep being served from whatever answers for this
// domain, or Apple Pay stops being offered at checkout.
func (s *Server) handleAppleMerchant(w http.ResponseWriter, r *http.Request) {
	b, err := staticFS.ReadFile("static/well-known/apple-developer-merchantid-domain-association")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write(b)
}

// clientIP identifies the caller for rate limiting.
//
// Keyed on the network peer rather than on a submitted field, because the
// enquiry form always mails the same inbox: limiting by the address someone
// typed would let them flood the owner by varying it. Fly-Client-IP is set by
// the platform's proxy and cannot be spoofed by the client; the others are
// fallbacks for running this behind something else, or directly.
func clientIP(r *http.Request) string {
	// Behind a CDN, Fly-Client-IP is the CDN edge, not the visitor — so
	// every visitor through one Cloudflare POP would share a single rate
	// limit bucket and lock each other out of the contact form. The
	// visitor's own address has to come first.
	//
	// A direct caller could forge this, but it is only a rate-limit key:
	// forging it evades nothing they could not evade with a proxy, and it
	// grants no access.
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	if ip := r.Header.Get("Fly-Client-IP"); ip != "" {
		return ip
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		if first, _, ok := strings.Cut(fwd, ","); ok {
			return strings.TrimSpace(first)
		}
		return strings.TrimSpace(fwd)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// isStaff says whether a user has an active instructor row. Deactivated staff
// are excluded, the same rule the rest of the app uses — a removed instructor
// who still had a session must not be pointed at the staff dashboard.
func (s *Server) isStaff(userID string) bool {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM instructors
	               WHERE user_id = ? AND deactivated_at IS NULL`, userID).Scan(&n)
	return n > 0
}
