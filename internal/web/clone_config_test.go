package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/store"
	"github.com/srikrishna180/driving-schools/internal/testdb"
)

// Every other test in this package runs against config.DriveAcademy,
// which is one shape out of many: it has gearboxes, prepaid packages,
// a learner logbook and travel time between jobs. A clinic has none of
// those, and each is an "empty switches it off" branch that nothing
// else here executes.
//
// This matters more than coverage usually does, because the app is
// cloned per customer. A branch that panics only when Packages is
// empty is not a bug that one school hits — it is a bug that waits in
// the box for whichever clone is configured that way, and is found by
// their customers rather than by us.
func serverWith(t *testing.T, cfg config.School) (*Server, http.Handler) {
	t.Helper()
	db, err := store.Open(testdb.Open(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	s := New(db, cfg, auth.NewManager(db, "test-secret"), nil, "test-secret",
		"http://localhost:8080", nil, "", email.LogOnly{})
	return s, s.Routes(http.Dir("."))
}

// A clinic: consultations, no gearboxes, no bundles, no logbook, and
// nobody driving between appointments.
func clinicConfig() config.School {
	c := config.DriveAcademy
	c.Transmissions = nil
	c.Packages = nil
	c.Logbook = domain.LogbookRule{}
	c.TravelBufferMinutes = 0
	c.AllowMultipleSlots = false
	c.MaxSlotsPerBooking = 1
	return c
}

// The barest clone that could still be a business: one service, no
// extras of any kind.
func minimalConfig() config.School {
	m := clinicConfig()
	if len(m.Services) > 0 {
		m.Services = m.Services[:1]
	}
	m.CancellationTiers = nil
	return m
}

func TestEveryPageSurvivesACloneShapedConfig(t *testing.T) {
	shapes := map[string]config.School{
		"a driving school": config.DriveAcademy,
		"a clinic":         clinicConfig(),
		"the barest clone": minimalConfig(),
	}

	// Public pages anyone can reach, then the signed-in ones. A clone
	// that 500s on its own booking page has no business being deployed.
	public := []string{
		"/", "/book", "/lessons", "/packages", "/services", "/contact",
		"/terms", "/privacy", "/service-areas", "/testimonials",
		"/sitemap.xml", "/robots.txt",
	}
	staff := []string{
		"/dashboard", "/bookings", "/clients", "/availability",
		"/settings", "/insights", "/activity", "/catalogue",
		"/instructors", "/bookings/new",
	}
	customer := []string{"/my-bookings", "/my-account", "/my-credit"}

	for name, cfg := range shapes {
		t.Run(name, func(t *testing.T) {
			s, h := serverWith(t, cfg)

			visit := func(path string, cookie *http.Cookie) {
				r := httptest.NewRequest("GET", path, nil)
				if cookie != nil {
					r.AddCookie(cookie)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)

				if w.Code >= 500 {
					t.Errorf("%s returned %d\n%s", path, w.Code,
						firstLines(w.Body.String(), 3))
				}
				// A page that renders its own template source or a Go
				// error string has failed even with a 200.
				for _, leak := range []string{"<no value>", "can't evaluate field",
					"nil pointer", "index out of range"} {
					if strings.Contains(w.Body.String(), leak) {
						t.Errorf("%s rendered %q — a template hit a gap in this config",
							path, leak)
					}
				}
			}

			for _, p := range public {
				visit(p, nil)
			}
			owner := signIn(t, s, "owner@owner.com")
			for _, p := range staff {
				visit(p, owner)
			}
			learner := signIn(t, s, "user1@user1.com")
			for _, p := range customer {
				visit(p, learner)
			}
		})
	}
}

// The booking funnel is the one path that must work in every clone:
// it is the only one that takes money.
func TestTheBookingFunnelWorksInEveryShape(t *testing.T) {
	for name, cfg := range map[string]config.School{
		"a driving school": config.DriveAcademy,
		"a clinic":         clinicConfig(),
		"the barest clone": minimalConfig(),
	} {
		t.Run(name, func(t *testing.T) {
			_, h := serverWith(t, cfg)

			r := httptest.NewRequest("GET", "/book", nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("/book returned %d", w.Code)
			}
			body := w.Body.String()

			// A clone with no gearboxes must not be asked which gearbox.
			if len(cfg.Transmissions) == 0 {
				for _, word := range []string{"Automatic", "Manual", "Transmission"} {
					if strings.Contains(body, word) {
						t.Errorf("a clone with no transmissions still asks about %q",
							word)
					}
				}
			}
			// And one with no bundles must not advertise them.
			if len(cfg.Packages) == 0 && strings.Contains(body, "Save $") {
				t.Error("a clone with no packages still advertises a saving")
			}
		})
	}
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
