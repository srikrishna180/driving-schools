package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/catalog"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/hx"
)

// The shop: what the school sells, edited by the owner.
//
// Owner-only, and 404 rather than 403 for an instructor, same as the
// activity log: prices across the school are not an individual
// instructor's business, and a 403 would confirm the page exists.

type catalogueView struct {
	Title      string
	SchoolName string
	Staff      Staff
	Nav        string
	Message    string
	Error      string

	Services []catalog.Service
	Packages []catalog.Package

	// Editing is the id of the row whose form is open, so the page can be
	// a list that turns one row into a form rather than a list of forms.
	Editing string
	// Adding says which "new" form is open: "service" or "package".
	Adding string

	// A fixed price here stops being a discount if an hourly rate on
	// the settings page overtakes it, and that page is not visible
	// from this one.
	PriceWarnings []config.PriceAnomaly
	Unchargeable  []config.Unchargeable
}

func (s *Server) handleCatalogue(w http.ResponseWriter, r *http.Request) {
	s.renderCatalogue(w, r, catalogueView{
		Editing: r.URL.Query().Get("edit"),
		Adding:  r.URL.Query().Get("add"),
	})
}

func (s *Server) renderCatalogue(w http.ResponseWriter, r *http.Request, view catalogueView) {
	st := staffFrom(r)
	_, schoolName, _, _ := s.tenant()

	// Load rather than Services/Packages: this is usually the first page
	// an owner opens after the upgrade, and it is the one that must not
	// greet them with an empty shop. Load seeds from the catalogue the
	// binary already ships with when the school has never had one.
	services, packages, err := catalog.Load(s.db, st.TenantID, s.cfg)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load what you sell.")
		return
	}

	view.Title = "Lessons and packages"
	view.SchoolName = schoolName
	view.Staff = st
	view.Nav = "catalogue"
	view.Services = services
	view.Packages = packages
	view.PriceWarnings = s.priceAnomalies(st.TenantID)
	view.Unchargeable = s.unchargeable(st.TenantID)

	s.renderApp(w, r, "catalogue", view, "catalogue")
}

// handleCatalogueSave is every write on the page: one action, chosen by an
// intent, the same shape the settings page uses. A separate route per verb
// would be five routes that all do the same three things.
func (s *Server) handleCatalogueSave(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	if err := r.ParseForm(); err != nil {
		fail(w, r, http.StatusBadRequest, "That form didn't come through.")
		return
	}

	// Seed before writing. The catalogue seeds itself the first time it is
	// read, and a POST can be the first thing that touches it — the add
	// links are GETs, but an htmx retry or a bookmarked form is not. Write
	// first and the seed arrives afterwards, re-stocking the shop with the
	// factory catalogue and colliding with whatever the owner just added.
	if _, _, err := catalog.Load(s.db, st.TenantID, s.cfg); err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load what you sell.")
		return
	}

	intent := r.FormValue("intent")
	id := r.FormValue("id")
	var view catalogueView

	switch intent {
	case "service":
		in := config.Service{
			Name:        r.FormValue("name"),
			Minutes:     atoiOr(r.FormValue("minutes"), 0),
			Description: r.FormValue("description"),
			Price:       dollarsOr(r.FormValue("price"), 0),
		}
		if err := catalog.SaveService(s.db, st.TenantID, id, in); err != nil {
			view.Error = humanCatalogueError(err)
			// Keep their form open with what they typed still in it —
			// closing it and making them start again is the worst thing a
			// validation message can do.
			view.Editing, view.Adding = id, addingIf(id == "", "service")
			break
		}
		view.Message = savedOrAdded(id, in.Name)
		s.afterCatalogueWrite(st, "service", in.Name, id)

	case "package":
		in := config.Package{
			Slug:        r.FormValue("slug"),
			Name:        r.FormValue("name"),
			Price:       dollarsOr(r.FormValue("price"), 0),
			CreditValue: dollarsOr(r.FormValue("creditValue"), 0),
			Blurb:       r.FormValue("blurb"),
			Note:        r.FormValue("note"),
		}
		if err := catalog.SavePackage(s.db, st.TenantID, id, in, r.Form["includes"]); err != nil {
			view.Error = humanCatalogueError(err)
			view.Editing, view.Adding = id, addingIf(id == "", "package")
			break
		}
		view.Message = savedOrAdded(id, in.Name)
		s.afterCatalogueWrite(st, "package", in.Name, id)

	case "delete_service":
		name := r.FormValue("name")
		if err := catalog.DeleteService(s.db, st.TenantID, id); err != nil {
			view.Error = humanCatalogueError(err)
			break
		}
		view.Message = name + " is no longer offered. Lessons already booked keep their length and price."
		s.afterCatalogueWrite(st, "service", name, "deleted")

	case "delete_package":
		name := r.FormValue("name")
		if err := catalog.DeletePackage(s.db, st.TenantID, id); err != nil {
			view.Error = humanCatalogueError(err)
			break
		}
		view.Message = name + " is off sale. Credit already bought is untouched."
		s.afterCatalogueWrite(st, "package", name, "deleted")

	case "order_services", "order_packages":
		table := "services"
		if intent == "order_packages" {
			table = "packages"
		}
		if err := catalog.SetOrder(s.db, table, st.TenantID, r.Form["id"]); err != nil {
			view.Error = humanCatalogueError(err)
			break
		}
		s.catalogueChanged()
		// A drag is not worth a sentence. The list is already in the new
		// order on screen; saying "saved" under it would be noise on every
		// nudge.

	default:
		fail(w, r, http.StatusBadRequest, "That isn't something this page does.")
		return
	}

	// A full page load (no htmx) gets a redirect, so a refresh does not
	// resubmit. htmx gets the page back in place.
	if !hx.IsRequest(r) && view.Error == "" {
		http.Redirect(w, r, "/catalogue", http.StatusSeeOther)
		return
	}
	s.renderCatalogue(w, r, view)
}

// afterCatalogueWrite drops the cache and writes the audit line. Price
// changes are exactly the kind of thing the activity log exists for: they
// decide what every future customer is charged.
func (s *Server) afterCatalogueWrite(st Staff, kind, name, id string) {
	s.catalogueChanged()

	what, detail := "catalogue.updated", "Updated "+kind+" "+name
	switch id {
	case "":
		what, detail = "catalogue.added", "Added "+kind+" "+name
	case "deleted":
		what, detail = "catalogue.removed", "Removed "+kind+" "+name
	}
	booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name, what, detail,
		"catalogue", "", s.now())
}

func savedOrAdded(id, name string) string {
	if id == "" {
		return name + " is now on sale."
	}
	return name + " saved."
}

func addingIf(cond bool, kind string) string {
	if cond {
		return kind
	}
	return ""
}

// humanCatalogueError keeps the service's own validation wording, which
// describes the input, and translates only the sentinel — "no such item"
// is the answer for somebody else's id and must not read as "forbidden".
func humanCatalogueError(err error) string {
	if errors.Is(err, catalog.ErrNotFound) {
		return "That item no longer exists — someone may have removed it."
	}
	return err.Error()
}

func atoiOr(s string, fallback int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		return v
	}
	return fallback
}

// dollarsOr parses a money field, tolerating the dollar sign and the
// commas people type without thinking about it.
func dollarsOr(s string, fallback float64) float64 {
	s = strings.TrimSpace(strings.NewReplacer("$", "", ",", "", " ", "").Replace(s))
	if s == "" {
		return fallback
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return v
	}
	return fallback
}
