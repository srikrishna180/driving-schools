package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// post sends a form to the catalogue as whoever the cookie is.
func postCatalogue(t *testing.T, h http.Handler, cookie *http.Cookie, form url.Values) string {
	t.Helper()
	r := httptest.NewRequest("POST", "/catalogue", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("HX-Request", "true")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Body.String()
}

func getCatalogue(t *testing.T, h http.Handler, cookie *http.Cookie) (int, string) {
	t.Helper()
	r := httptest.NewRequest("GET", "/catalogue", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// The catalogue names every price in the school. An instructor gets the
// same answer as a stranger — 404, not 403, so the response cannot be used
// to confirm the page is there.
func TestTheShopIsOwnerOnly(t *testing.T) {
	s, h := testServer(t)

	var email string
	err := s.db.QueryRow(`SELECT u.email FROM user u JOIN instructors i ON i.user_id = u.id
	                      WHERE i.role != 'owner' AND i.deactivated_at IS NULL LIMIT 1`).Scan(&email)
	if err != nil {
		t.Skip("no non-owner instructor in the fixture")
	}

	code, body := getCatalogue(t, h, signIn(t, s, email))
	if code != http.StatusNotFound {
		t.Errorf("an instructor got %d, want 404", code)
	}
	if strings.Contains(body, "Lesson lengths") {
		t.Error("an instructor was sent the catalogue")
	}
}

// The catalogue used to be Go literals. Migrating must not empty the shop:
// the first read seeds from the configuration the binary already carries.
func TestTheShopSeedsItselfFromTheConfiguredCatalogue(t *testing.T) {
	s, h := testServer(t)
	_, body := getCatalogue(t, h, signIn(t, s, "owner@owner.com"))

	for _, want := range []string{"1 hour lesson", "Gold Package"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q is missing — the catalogue did not seed", want)
		}
	}
}

func TestTheOwnerCanAddEditAndRemoveALesson(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	postCatalogue(t, h, cookie, url.Values{
		"intent": {"service"}, "name": {"45 minute lesson"}, "minutes": {"45"},
	})
	_, body := getCatalogue(t, h, cookie)
	if !strings.Contains(body, "45 minute lesson") {
		t.Fatal("the new lesson length is not on the page")
	}

	id := firstEditID(t, body, "45 minute lesson")

	postCatalogue(t, h, cookie, url.Values{
		"intent": {"service"}, "id": {id},
		"name": {"45 min intro"}, "minutes": {"45"}, "price": {"55"},
	})
	_, body = getCatalogue(t, h, cookie)
	if !strings.Contains(body, "45 min intro") || strings.Contains(body, "45 minute lesson") {
		t.Error("the edit did not replace the old row")
	}
	if !strings.Contains(body, "$55.00") {
		t.Error("the flat price was not saved")
	}

	postCatalogue(t, h, cookie, url.Values{
		"intent": {"delete_service"}, "id": {id}, "name": {"45 min intro"},
	})
	_, body = getCatalogue(t, h, cookie)
	if strings.Contains(body, "45 min intro") {
		t.Error("the lesson length is still on sale after being removed")
	}
}

// A school with nothing to sell has a booking page that cannot be used.
func TestTheLastLessonLengthCannotBeRemoved(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	_, body := getCatalogue(t, h, cookie)
	for range 20 {
		// Only the lesson-length section: an edit id picked from the whole
		// page is usually a package's, and deleting a package by the
		// service route answers "no such item" forever.
		id := anyEditID(lessonSection(body))
		if id == "" {
			break
		}
		// The refusal is on the POST's own response. Re-fetching the page
		// afterwards shows a catalogue with no error on it, which is what
		// an earlier version of this test kept reading.
		said := postCatalogue(t, h, cookie, url.Values{
			"intent": {"delete_service"}, "id": {id},
		})
		if strings.Contains(said, "Keep at least one lesson length") {
			return
		}
		_, body = getCatalogue(t, h, cookie)
	}
	t.Error("the owner emptied the catalogue of lesson lengths")
}

// Credit below price is a package that charges extra for paying up front,
// and the saving the page advertises would be negative.
func TestAPackageCannotGiveBackLessCreditThanItCosts(t *testing.T) {
	s, h := testServer(t)
	body := postCatalogue(t, h, signIn(t, s, "owner@owner.com"), url.Values{
		"intent": {"package"}, "name": {"Upside down"},
		"price": {"100"}, "creditValue": {"50"},
	})
	if !strings.Contains(body, "charge extra for paying up front") {
		t.Error("the package was accepted")
	}
}

// The slug is in the URL and pairs with the marketing site's own list. Two
// packages claiming one address is a link that leads to whichever row the
// query happened to return.
func TestTwoPackagesCannotShareAWebAddress(t *testing.T) {
	s, h := testServer(t)
	body := postCatalogue(t, h, signIn(t, s, "owner@owner.com"), url.Values{
		"intent": {"package"}, "name": {"Copy"}, "slug": {"starter-kit"},
		"price": {"10"}, "creditValue": {"10"},
	})
	if !strings.Contains(body, "already uses that web address") {
		t.Errorf("the duplicate slug was not explained; got:\n%s", firstNote(body))
	}
}

// A price change has to reach the pages that quote it on the next request,
// or an owner drops a price and the booking page keeps charging the old one.
func TestEditingAPackageChangesWhatTheShopWindowSays(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	postCatalogue(t, h, cookie, url.Values{
		"intent": {"package"}, "name": {"Weekend Special"},
		"price": {"120"}, "creditValue": {"140"},
	})

	r := httptest.NewRequest("GET", "/packages", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "Weekend Special") {
		t.Fatal("the new package is not on the public catalogue page")
	}

	_, body := getCatalogue(t, h, cookie)
	id := firstEditID(t, body, "Weekend Special")
	postCatalogue(t, h, cookie, url.Values{
		"intent": {"package"}, "id": {id}, "name": {"Weekend Special"},
		"price": {"99"}, "creditValue": {"140"},
	})

	r = httptest.NewRequest("GET", "/packages", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "$99.00") {
		t.Error("the public page is still quoting the old price")
	}
}

// firstEditID digs the row id out of the rendered Edit link beside a name.
func firstEditID(t *testing.T, body, name string) string {
	t.Helper()
	at := strings.Index(body, name)
	if at < 0 {
		t.Fatalf("%q is not on the page", name)
	}
	rest := body[at:]
	id := anyEditID(rest)
	if id == "" {
		t.Fatalf("no edit link after %q", name)
	}
	return id
}

func anyEditID(body string) string {
	at := strings.Index(body, "/catalogue?edit=")
	if at < 0 {
		return ""
	}
	rest := body[at+len("/catalogue?edit="):]
	end := strings.IndexAny(rest, `"'`)
	if end < 0 {
		return ""
	}
	return rest[:end]
}

// lessonSection is the markup between the two card headings, so a test
// looking for a lesson length cannot pick up a package by mistake.
func lessonSection(body string) string {
	from := strings.Index(body, "Lesson lengths")
	if from < 0 {
		return ""
	}
	rest := body[from:]
	if head := strings.Index(rest, `card-title">Packages<`); head > 0 {
		return rest[:head]
	}
	return rest
}

func firstNote(body string) string {
	at := strings.Index(body, "note-bad")
	if at < 0 {
		return "(no error shown)"
	}
	end := at + 200
	if end > len(body) {
		end = len(body)
	}
	return body[at:end]
}
