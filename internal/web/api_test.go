package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func getJSON(t *testing.T, h http.Handler, path string, into any) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	if into != nil && w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			t.Fatalf("%s returned unparseable JSON: %v\n%s", path, err, w.Body.String())
		}
	}
	return w
}

func TestTheAPIServesTheBrochureInOneCall(t *testing.T) {
	// One request, not one per section: a waterfall of fetches is how a
	// React page ends up slower than the HTML it replaced.
	_, h := testServer(t)

	var site siteResponse
	w := getJSON(t, h, "/api/v1/site", &site)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	if site.Name == "" || site.Phone == "" || site.Timezone == "" {
		t.Errorf("incomplete site payload: %+v", site)
	}
	if len(site.Suburbs) == 0 || len(site.Instructors) == 0 || len(site.Hours) == 0 {
		t.Error("the brochure would render empty sections")
	}
	if site.Reviews == 0 || site.Rating == 0 {
		t.Error("no rating to show")
	}
}

func TestTheAPIPricesAgainstTheInstructorAsked(t *testing.T) {
	// Rates differ between instructors. Returning one instructor's price
	// for another's calendar is the published-price bug in a new place.
	s, h := testServer(t)

	var people []instructorView
	var opts bookingOptionsResponse
	getJSON(t, h, "/api/v1/booking-options", &opts)
	people = opts.Instructors
	if len(people) < 2 {
		t.Skip("need two instructors with different rates")
	}

	for _, p := range people {
		var got bookingOptionsResponse
		getJSON(t, h, "/api/v1/booking-options?instructor="+p.ID, &got)
		for _, svc := range got.Services {
			want := s.cfg.PriceForDuration(svc.Minutes, p.HourlyRate)
			if svc.Price != want {
				t.Errorf("%s / %d min: price %v, want %v", p.Name, svc.Minutes, svc.Price, want)
			}
		}
	}
}

func TestTheAPIRefusesALessonLengthNobodySells(t *testing.T) {
	// An arbitrary duration would price at the hourly rate and quietly
	// sell something the school does not offer.
	_, h := testServer(t)

	w := getJSON(t, h, "/api/v1/availability?instructor=x&minutes=37", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", w.Code)
	}
	var e apiError
	json.Unmarshal(w.Body.Bytes(), &e)
	if e.Field != "minutes" {
		t.Errorf("the error does not name the bad field: %+v", e)
	}
}

func TestTheAPIAndTheHTMLOfferTheSameSlots(t *testing.T) {
	// Two renderers of one calendar is exactly the drift this rewrite is
	// supposed to avoid, so it is a test rather than an intention.
	s, h := testServer(t)

	var opts bookingOptionsResponse
	getJSON(t, h, "/api/v1/booking-options", &opts)
	if len(opts.Instructors) == 0 {
		t.Skip("no instructors")
	}
	id := opts.Instructors[0].ID
	_, _, tz, _ := s.tenant()
	date := "2027-03-01"
	_ = tz

	var cal calendarPanel
	getJSON(t, h, "/api/v1/availability?instructor="+id+"&minutes=60&date="+date, &cal)

	html := httptest.NewRecorder()
	h.ServeHTTP(html, httptest.NewRequest("GET", "/slots?instructor="+id+"&minutes=60&date="+date, nil))

	for _, slot := range cal.Times {
		if !contains(html.Body.String(), slot) {
			t.Errorf("the API offers %s and the HTML does not", slot)
		}
	}
}

func TestTheViewerEndpointAnswersBeforeAnyoneSignsIn(t *testing.T) {
	// The navigation renders from this. The old marketing site showed
	// neither "Log in" nor "My account" until a cross-origin request came
	// back, which is the gap this removes.
	_, h := testServer(t)

	var v viewerResponse
	w := getJSON(t, h, "/api/v1/viewer", &v)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want 200 even for a stranger", w.Code)
	}
	if v.SignedIn {
		t.Error("a request with no cookie came back signed in")
	}
}

func TestTheViewerEndpointNamesTheRole(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	r := httptest.NewRequest("GET", "/api/v1/viewer", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var v viewerResponse
	json.Unmarshal(w.Body.Bytes(), &v)
	if !v.SignedIn || v.Role != "owner" {
		t.Errorf("viewer = %+v, want a signed-in owner", v)
	}
}

func TestThePublishedTermsComeFromTheFeeSchedule(t *testing.T) {
	// Written as prose in the front end, these would drift from what is
	// charged — the defect this whole scale replaced.
	s, h := testServer(t)

	var out struct {
		NoticeWindow float64 `json:"noticeWindow"`
		Tiers        []struct {
			WithinHours float64 `json:"withinHours"`
			Fee         string  `json:"fee"`
		} `json:"tiers"`
	}
	getJSON(t, h, "/api/v1/terms", &out)

	if len(out.Tiers) != len(s.school().CancellationTiers) {
		t.Fatalf("%d tiers published, %d configured", len(out.Tiers), len(s.school().CancellationTiers))
	}
	// Widest window first, which is the order a customer meets them.
	for i := 1; i < len(out.Tiers); i++ {
		if out.Tiers[i].WithinHours >= out.Tiers[i-1].WithinHours {
			t.Errorf("tiers are not ordered widest first: %+v", out.Tiers)
		}
	}
}

func TestEveryPackageTheAPISellsHasASlugTheCheckoutKnows(t *testing.T) {
	// The drift that 404'd customers mid-payment.
	s, h := testServer(t)

	var pkgs []packageResponse
	getJSON(t, h, "/api/v1/packages", &pkgs)
	if len(pkgs) == 0 {
		t.Fatal("no packages")
	}
	for _, p := range pkgs {
		if _, ok := s.cfg.PackageBySlug(p.Slug); !ok {
			t.Errorf("the API sells %q, which the checkout does not know", p.Slug)
		}
		if p.Price <= 0 {
			t.Errorf("%s is priced at %v", p.Slug, p.Price)
		}
	}
}

func TestAPIResponsesAreNeverSharedCached(t *testing.T) {
	// They carry a session's data or a live slot list.
	_, h := testServer(t)

	w := getJSON(t, h, "/api/v1/viewer", nil)
	if cc := w.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

func contains(h, n string) bool {
	for i := 0; i+len(n) <= len(h); i++ {
		if h[i:i+len(n)] == n {
			return true
		}
	}
	return false
}

func TestNoListEndpointAnswersNull(t *testing.T) {
	// A nil Go slice marshals to JSON null. An API that answers null for
	// "no rows" makes every client defend against it, and the first one
	// that forgot crashed on .length in the browser.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")

	paths := []string{
		"/api/v1/testimonials", "/api/v1/videos", "/api/v1/packages",
		"/api/v1/lesson-prices", "/api/v1/my-bookings", "/api/v1/my-credit",
	}
	for _, path := range paths {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("%s returned %d", path, w.Code)
			continue
		}

		var any any
		if err := json.Unmarshal(w.Body.Bytes(), &any); err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if hasNullList(any) {
			t.Errorf("%s answers null where a list belongs: %s", path, w.Body.String())
		}
	}
}

// hasNullList reports whether any value in the document is JSON null,
// which for these endpoints only ever means an uninitialised slice.
func hasNullList(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case map[string]any:
		for _, inner := range t {
			if hasNullList(inner) {
				return true
			}
		}
	case []any:
		for _, inner := range t {
			if hasNullList(inner) {
				return true
			}
		}
	}
	return false
}
