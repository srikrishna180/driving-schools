package hx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func req(headers map[string]string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return r
}

func TestAPlainBrowserRequestIsNotPartial(t *testing.T) {
	// The property that keeps every URL working without JavaScript: no
	// headers means render the whole page.
	r := req(nil)
	if IsRequest(r) {
		t.Error("a plain request is not an htmx request")
	}
	if IsPartial(r) {
		t.Error("a plain request must render a full page")
	}
}

func TestRequestTypeDecidesPageOrFragment(t *testing.T) {
	full := req(map[string]string{HeaderRequest: "true", HeaderRequestType: "full"})
	if IsPartial(full) {
		t.Error(`HX-Request-Type "full" means a whole page`)
	}

	partial := req(map[string]string{HeaderRequest: "true", HeaderRequestType: "partial"})
	if !IsPartial(partial) {
		t.Error(`HX-Request-Type "partial" means a fragment`)
	}
}

func TestSourceAndTargetReturnJustTheID(t *testing.T) {
	// htmx 4 sends "tag#id"; handlers want the id.
	r := req(map[string]string{
		HeaderSource: "button#save-week",
		HeaderTarget: "div#schedule",
	})
	if got := Source(r); got != "save-week" {
		t.Errorf("Source = %q, want save-week", got)
	}
	if got := Target(r); got != "schedule" {
		t.Errorf("Target = %q, want schedule", got)
	}
}

func TestAnElementWithNoIDGivesAnEmptySource(t *testing.T) {
	// htmx omits the "#id" part entirely for an anonymous element, and
	// returning "button" would look like an id to a handler switching on it.
	if got := Source(req(map[string]string{HeaderSource: "button"})); got != "" {
		t.Errorf("Source = %q, want empty", got)
	}
}

func TestSeeOtherUsesTheRightMechanismForEachCaller(t *testing.T) {
	// htmx: a plain 302 would be followed by fetch() and the whole page
	// swapped into a div, so it has to be told explicitly.
	w := httptest.NewRecorder()
	SeeOther(w, req(map[string]string{HeaderRequest: "true"}), "/bookings")
	if got := w.Header().Get(HeaderRedirect); got != "/bookings" {
		t.Errorf("HX-Redirect = %q", got)
	}
	if w.Code != http.StatusNoContent {
		t.Errorf("status %d, want 204 so nothing is swapped", w.Code)
	}

	// A browser with no JavaScript needs a real redirect.
	w = httptest.NewRecorder()
	SeeOther(w, req(nil), "/bookings")
	if w.Code != http.StatusSeeOther {
		t.Errorf("status %d, want 303", w.Code)
	}
	if got := w.Header().Get("Location"); got != "/bookings" {
		t.Errorf("Location = %q", got)
	}
}

func TestResponseHelpersSetTheHeadersHtmxReads(t *testing.T) {
	w := httptest.NewRecorder()
	Trigger(w, "booking:cancelled")
	Retarget(w, "#error-banner")
	Reswap(w, "outerHTML")
	PushURL(w, "/bookings?q=jordan")

	for header, want := range map[string]string{
		HeaderTrigger:  "booking:cancelled",
		HeaderRetarget: "#error-banner",
		HeaderReswap:   "outerHTML",
		HeaderPushURL:  "/bookings?q=jordan",
	} {
		if got := w.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestNoContentIsOneOfTheTwoStatusesHtmxWillNotSwap(t *testing.T) {
	w := httptest.NewRecorder()
	NoContent(w)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", w.Code)
	}
}
