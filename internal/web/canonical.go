package web

import (
	"net/http"
	"strings"
)

// One hostname, so search engines see one site.
//
// After the cutover the same content answers on driveacademy.au,
// www.driveacademy.au and app.driveacademy.au. Left alone that is three
// copies of one business competing with each other, and Google picks the
// winner. Everything redirects to the canonical host.
//
// Two things are deliberately NOT redirected:
//
//   - Anything under /api/. The Stripe webhook is registered against
//     app.driveacademy.au, and a POST that answers 301 is a webhook that
//     may never be delivered. It keeps working on whichever host Stripe
//     was given until that registration is changed.
//   - /.well-known/. Apple fetches the Pay domain association by exact
//     host, and a redirect fails the verification.
//
// Only GET and HEAD are redirected at all: bouncing a form post loses the
// body, and the browser would re-send it to a URL the user never chose.
func (s *Server) canonicalHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read per request rather than captured when routes are built, so
		// the canonical host follows appURL instead of freezing whatever
		// it was at start-up.
		canonical := strings.TrimPrefix(strings.TrimPrefix(s.appURL, "https://"), "http://")
		canonical = strings.TrimSuffix(canonical, "/")

		host := r.Host
		if i := strings.IndexByte(host, ':'); i >= 0 {
			host = host[:i]
		}

		skip := canonical == "" ||
			host == "" ||
			host == canonical ||
			// A canonical with a port, or on localhost, is a development
			// or test configuration. Redirecting to it would send a
			// browser somewhere that does not exist off this machine —
			// and in tests it bounced every request to localhost:8080.
			strings.Contains(canonical, ":") ||
			strings.HasPrefix(canonical, "localhost") ||
			strings.HasPrefix(host, "localhost") ||
			strings.HasSuffix(host, ".fly.dev") ||
			strings.HasPrefix(r.URL.Path, "/api/") ||
			strings.HasPrefix(r.URL.Path, "/.well-known/") ||
			(r.Method != http.MethodGet && r.Method != http.MethodHead)

		if skip {
			next.ServeHTTP(w, r)
			return
		}

		// 301: this is a permanent move and the point is for search to
		// consolidate on one host. The exclusions above are what make a
		// permanent redirect safe here.
		target := "https://" + canonical + r.URL.RequestURI()
		http.Redirect(w, r, target, http.StatusMovedPermanently)
	})
}
