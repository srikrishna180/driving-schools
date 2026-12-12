package web

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

type packagesView struct {
	Title      string
	SchoolName string
	Packages   []config.Package
	SignedIn   bool
	Credit     float64
}

// handlePackages shows the catalogue.
//
// 404 when the deployment sells none, rather than an empty page: a plumber
// has no packages and should not have a page saying so.
func (s *Server) handlePackages(w http.ResponseWriter, r *http.Request) {
	if !s.school().PackagesEnabled() {
		http.NotFound(w, r)
		return
	}

	_, schoolName, _, _ := s.tenant()
	view := packagesView{
		Title:      "Packages",
		SchoolName: schoolName,
		Packages:   s.school().Packages,
	}

	if user, err := s.sessions.FromRequest(r); err == nil {
		if c, err := s.customerFor(user); err == nil {
			view.SignedIn = true
			view.Credit, _ = booking.AvailableBalance(s.db, c.TenantID, c.ClientID)
		}
	}

	renderPublic(w, r, "packages", view, s.site(r, "", "", ""))
}

type buyView struct {
	Title          string
	SchoolName     string
	Package        config.Package
	ClientSecret   string
	PublishableKey string
	Error          string
}

// handleBuyPackage opens a payment for a bundle.
//
// Signing in is required, unlike booking. Credit belongs to an account —
// there would be nowhere to put it otherwise, and no way for a guest to
// prove later that it was theirs.
func (s *Server) handleBuyPackage(w http.ResponseWriter, r *http.Request) {
	if !s.school().PackagesEnabled() {
		http.NotFound(w, r)
		return
	}

	slug := r.PathValue("slug")
	pkg, ok := s.school().PackageBySlug(slug)
	if !ok {
		// A slug from a URL is not evidence a package exists.
		http.NotFound(w, r)
		return
	}

	user, err := s.sessions.FromRequest(r)
	if err != nil {
		hx.SeeOther(w, r, "/login?returnTo=/packages/"+slug)
		return
	}
	customer, err := s.customerFor(user)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load your account.")
		return
	}

	_, schoolName, _, _ := s.tenant()
	view := buyView{
		Title:          pkg.Name,
		SchoolName:     schoolName,
		Package:        pkg,
		PublishableKey: s.stripeKey,
	}

	if s.stripe == nil {
		view.Error = "Card payment isn't available right now. Please call us."
		renderNamed(w, r, "buy", view, http.StatusServiceUnavailable)
		return
	}

	// The price comes from config, never from the request. A package is
	// chosen by slug; what it costs is ours to decide.
	intent, err := s.stripe.CreateIntent(r.Context(), pkg.Price, s.cfg.Currency,
		map[string]string{
			"kind":        "package",
			"packageSlug": pkg.Slug,
			"packageName": pkg.Name,
			"clientId":    customer.ClientID,
			// Carried so fulfilment credits the agreed value even if the
			// catalogue changes between purchase and webhook.
			"creditValue": formatMoney(pkg.CreditValue),
		})
	if err != nil {
		slog.Error("could not open a package payment", "err", err)
		view.Error = "We couldn't start the payment. Please try again."
		renderNamed(w, r, "buy", view, http.StatusBadGateway)
		return
	}

	view.ClientSecret = intent.ClientSecret
	renderPublic(w, r, "buy", view, s.site(r, "", "", ""))
}

// formatMoney renders an amount for carrying through Stripe metadata,
// where everything is a string.
func formatMoney(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}
