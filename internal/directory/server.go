package directory

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Server is the public face of the directory: the lookup the app calls,
// and the pages the App Store requires a product to have — a support
// page and a privacy policy, at stable URLs.
type Server struct {
	dir   *Directory
	log   *slog.Logger
	limit *limiter

	// now is injectable so the rate-limit test does not sleep.
	now func() time.Time
}

func NewServer(d *Directory, log *slog.Logger) *Server {
	return &Server{
		dir: d,
		log: log,
		// Per IP, not per address: the thing being prevented is somebody
		// walking a word list through it to learn which schools are
		// customers and where their servers are. A real instructor signs
		// in a handful of times a day.
		limit: newLimiter(30, time.Minute),
		now:   time.Now,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/school", s.handleLookup)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /privacy", page(privacyHTML))
	mux.HandleFunc("GET /support", page(supportHTML))
	mux.HandleFunc("GET /{$}", page(indexHTML))
	mux.Handle("GET /static/", staticFiles())
	return s.logging(mux)
}

type lookupRequest struct {
	Email string `json:"email"`

	// Sent instead of, or as well as, the address when the address found
	// nothing. A school whose staff are all on gmail has no domain to
	// match, and listing four personal addresses by hand does not
	// survive the fifth person being hired.
	Code string `json:"code"`
}

type lookupResponse struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow(clientIP(r), s.now()) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "Too many attempts. Try again in a minute.",
		})
		return
	}

	var req lookupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Couldn't read that request.",
		})
		return
	}

	// The code wins when it is given, because it is only ever typed
	// after the address has already failed.
	school, ok := School{}, false
	if strings.TrimSpace(req.Code) != "" {
		school, ok = s.dir.LookupCode(req.Code)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{
				"error": "That school code didn't match anything. Check it with whoever runs your school.",
			})
			return
		}
	} else {
		school, ok = s.dir.Lookup(req.Email)
	}
	if !ok {
		// Deliberately the same answer whether the domain is unknown or
		// the address is simply not one we have been told about: this
		// endpoint takes an unauthenticated email address, and it should
		// not become a way to ask "is this person a customer of yours?"
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": "We couldn't find a driving school for that address. If your school gave you a code, enter it below.",
		})
		return
	}

	writeJSON(w, http.StatusOK, lookupResponse{Name: school.Name, URL: school.URL})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"schools": s.dir.Count(),
	})
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := s.now()
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		// The address looked up is deliberately not logged. It is
		// somebody's work email, the log is the only place it would ever
		// be written down here, and nothing about running this service
		// needs it.
		s.log.Info("request",
			"method", r.Method, "path", r.URL.Path,
			"status", rec.status, "ms", s.now().Sub(start).Milliseconds())
	})
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func page(html string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(html))
	}
}

// clientIP prefers X-Forwarded-For because Caddy is the only thing bound
// to :443 here: without this every request looks like it came from
// 127.0.0.1 and the rate limit would be one shared bucket for the world.
func clientIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		if first, _, found := strings.Cut(fwd, ","); found {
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

/* ------------------------------------------------------------ throttling */

// limiter is the same shape as the booking app's, kept separate rather
// than shared: that one lives in package web beside the sign-in it
// guards, and exporting it to be reused here would make an internal
// detail of one package part of another's contract.
type limiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	max      int
	window   time.Duration
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{attempts: map[string][]time.Time{}, max: max, window: window}
}

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-l.window)
	kept := l.attempts[key][:0]
	for _, t := range l.attempts[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.max {
		l.attempts[key] = kept
		return false
	}
	l.attempts[key] = append(kept, now)
	return true
}
