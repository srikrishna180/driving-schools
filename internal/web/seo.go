package web

import (
	"encoding/xml"
	"net/http"
	"strings"
)

// robots.txt and sitemap.xml.
//
// Generated rather than kept as files, because a hand-maintained sitemap
// is a list that silently stops matching the routes. These are built from
// the same package list the checkout reads, so a package added to config
// appears in the sitemap without anyone remembering to add it.

// indexablePaths are the pages worth putting in front of a crawler.
//
// The booking flow, the account area and the staff product are all absent
// on purpose: transactional, personal, or private respectively. /thank-you
// is absent because it exists for one person, once.
func (s *Server) indexablePaths() []string {
	paths := []string{
		"/", "/lessons", "/packages", "/testimonials",
		"/service-areas", "/videos", "/contact", "/instructors",
		"/terms", "/privacy",
	}
	for _, p := range s.school().Packages {
		paths = append(paths, "/packages/"+p.Slug)
	}
	return paths
}

func (s *Server) handleRobots(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString("User-agent: *\n")

	// Disallowed rather than merely noindexed: there is no reason to spend
	// a crawl budget on a checkout, and a signed-in area answers a
	// redirect to anyone without a cookie anyway.
	for _, path := range []string{
		"/book", "/booking/", "/my-bookings", "/my-credit", "/my-account",
		"/dashboard", "/bookings", "/availability", "/clients", "/activity",
		"/team", "/settings", "/login", "/logout", "/thank-you",
		"/forgot-password", "/reset-password", "/accept-invite", "/api/",
	} {
		b.WriteString("Disallow: " + path + "\n")
	}

	// The calendar feed is signed; a crawler following one would be
	// fetching somebody's schedule.
	b.WriteString("Disallow: /calendar/\n")
	b.WriteString("\nSitemap: " + s.appURL + "/sitemap.xml\n")

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write([]byte(b.String()))
}

type urlEntry struct {
	Loc        string `xml:"loc"`
	ChangeFreq string `xml:"changefreq,omitempty"`
	Priority   string `xml:"priority,omitempty"`
}

type urlSet struct {
	XMLName xml.Name   `xml:"urlset"`
	NS      string     `xml:"xmlns,attr"`
	URLs    []urlEntry `xml:"url"`
}

func (s *Server) handleSitemap(w http.ResponseWriter, r *http.Request) {
	set := urlSet{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, path := range s.indexablePaths() {
		e := urlEntry{Loc: s.appURL + path, ChangeFreq: "weekly", Priority: "0.6"}
		if path == "/" {
			e.Priority = "1.0"
			e.ChangeFreq = "daily"
		}
		if strings.HasPrefix(path, "/packages") {
			e.Priority = "0.8"
		}
		set.URLs = append(set.URLs, e)
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write([]byte(xml.Header))
	xml.NewEncoder(w).Encode(set)
}
