package web

import (
	"strings"
	"testing"
)

// Anything you can click says so under the mouse.
//
// Tailwind v4's Preflight gives buttons `cursor: default`, so every
// button in the app was an arrow until this rule was added. It is one
// line in the stylesheet and nothing in Go reads it, which is exactly
// why it is worth a test: it can be dropped by a careless rebuild of
// the CSS and nothing else would notice.
func TestClickableThingsShowAPointer(t *testing.T) {
	raw, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatalf("no stylesheet embedded: %v", err)
	}
	css := string(raw)

	if !strings.Contains(css, "cursor: pointer") &&
		!strings.Contains(css, "cursor:pointer") {
		t.Fatal("the stylesheet has no pointer cursor at all")
	}

	// The rule covers buttons and selects, which are the two the
	// browser does not do for us.
	for _, want := range []string{"button", "select", "summary"} {
		if !strings.Contains(css, want) {
			t.Errorf("the stylesheet never mentions %q", want)
		}
	}

	if !strings.Contains(css, "not-allowed") {
		t.Error("disabled controls do not say they are disabled")
	}
}
