package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
)

func tier(hours, fee float64) domain.FeeTier {
	return domain.FeeTier{WithinHours: hours, FeeType: domain.FeePercent, FeeValue: fee}
}

// postSettings sends one intent to /settings as whoever the cookie is.
func postSettings(t *testing.T, h http.Handler, c *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "/settings", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(c)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// The scale starts as whatever the deployment was configured with, so an
// upgrade charges on its first day exactly what it charged the day before.
func TestTheScaleStartsAsTheConfiguredOne(t *testing.T) {
	s, _ := testServer(t)
	tenantID, _, _, err := s.tenant()
	if err != nil {
		t.Fatalf("tenant: %v", err)
	}

	tiers, err := booking.LoadTiers(s.db, tenantID, s.cfg.CancellationTiers)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(tiers) != len(s.cfg.CancellationTiers) {
		t.Fatalf("seeded %d tiers, configured %d", len(tiers), len(s.cfg.CancellationTiers))
	}

	again, err := booking.LoadTiers(s.db, tenantID, s.cfg.CancellationTiers)
	if err != nil {
		t.Fatalf("load again: %v", err)
	}
	if len(again) != len(tiers) {
		t.Errorf("reading seeded a second time: %d then %d", len(tiers), len(again))
	}
}

// What the owner sets is what the terms page publishes. They were one
// value in config for exactly that reason, and splitting where it is
// stored must not split what it means.
func TestChangingTheScaleChangesWhatTheTermsPagePublishes(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	tenantID, _, _, _ := s.tenant()

	tiers, err := booking.LoadTiers(s.db, tenantID, s.cfg.CancellationTiers)
	if err != nil || len(tiers) == 0 {
		t.Fatalf("no tiers to edit: %v", err)
	}

	// The tightest window is the one configured at 100%.
	var target booking.Tier
	for _, x := range tiers {
		if x.FeeValue == 100 {
			target = x
		}
	}
	if target.ID == "" {
		t.Skip("the configured scale has no 100% tier to change")
	}

	w := postSettings(t, h, cookie, url.Values{
		"intent": {"tier"}, "tier": {target.ID},
		"hours":   {"12"},
		"fee":     {"75"},
		"feeType": {"percent"},
	})
	if w.Code >= 400 {
		t.Fatalf("saving failed: %d %s", w.Code, w.Body.String())
	}

	terms := body(t, h, "/terms")
	if !strings.Contains(terms, "75%") {
		t.Error("the terms page does not publish the fee the owner just set")
	}
	// Not a bare "100%": the page carries a Tailwind class containing
	// that string, and matching it made this test fail on the stylesheet.
	if strings.Contains(terms, "forfeit 100%") {
		t.Error("the terms page still publishes the fee that was replaced")
	}
}

// A fee schedule anyone on staff can edit is one nobody can rely on.
func TestOnlyTheOwnerCanChangeTheScale(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "inst1@inst1.com")
	tenantID, _, _, _ := s.tenant()

	tiers, _ := booking.LoadTiers(s.db, tenantID, s.cfg.CancellationTiers)
	if len(tiers) == 0 {
		t.Skip("nothing seeded")
	}
	before := tiers[0]

	w := postSettings(t, h, cookie, url.Values{
		"intent": {"tier"}, "tier": {before.ID},
		"hours": {"12"}, "fee": {"0"}, "feeType": {"percent"},
	})
	if w.Code < 300 {
		t.Errorf("an instructor reached the owner's settings: %d", w.Code)
	}

	after, _ := booking.Tiers(s.db, tenantID)
	for _, a := range after {
		if a.ID == before.ID && a.FeeValue != before.FeeValue {
			t.Errorf("an instructor changed a fee: %v became %v", before.FeeValue, a.FeeValue)
		}
	}
}

// Two rules for the same window have no defined winner, and a fee decided
// by row order is how somebody is charged a figure the page never quoted.
func TestTwoRulesCannotShareAWindow(t *testing.T) {
	s, _ := testServer(t)
	tenantID, _, _, _ := s.tenant()
	if _, err := booking.LoadTiers(s.db, tenantID, s.cfg.CancellationTiers); err != nil {
		t.Fatalf("seed: %v", err)
	}

	err := booking.SaveTier(s.db, tenantID, "", tier(24, 40))
	if err == nil {
		t.Fatal("a second rule for 24 hours was accepted")
	}
	if !strings.Contains(err.Error(), "already a rule") {
		t.Errorf("the refusal does not explain itself: %v", err)
	}
}

// Nonsense is refused where the rule lives, so every caller inherits it —
// the web form, and anything that comes later.
func TestAFeeHasToMakeSense(t *testing.T) {
	s, _ := testServer(t)
	tenantID, _, _, _ := s.tenant()

	for _, c := range []struct {
		why  string
		in   domain.FeeTier
		want string
	}{
		{"a zero-hour window", tier(0, 50), "more than zero"},
		{"a window longer than three months", tier(24*120, 50), "three months"},
		{"a fee over 100%", tier(6, 150), "more than 100"},
		{"a negative fee", tier(6, -5), "cannot be negative"},
	} {
		err := booking.SaveTier(s.db, tenantID, "", c.in)
		if err == nil {
			t.Errorf("%s was accepted", c.why)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: the message does not say why (%v)", c.why, err)
		}
	}
}

// Removing the last rule is allowed: a school that charges nothing for a
// late cancellation is a real policy, not a broken configuration.
func TestTheScaleCanBeEmptiedCompletely(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	tenantID, _, _, _ := s.tenant()

	tiers, _ := booking.LoadTiers(s.db, tenantID, s.cfg.CancellationTiers)
	for _, x := range tiers {
		w := postSettings(t, h, cookie, url.Values{
			"intent": {"remove_tier"}, "tier": {x.ID},
		})
		if w.Code >= 400 {
			t.Fatalf("removing %v failed: %d", x.WithinHours, w.Code)
		}
	}

	left, _ := booking.Tiers(s.db, tenantID)
	if len(left) != 0 {
		t.Fatalf("%d rules survived", len(left))
	}
	// And the terms page still renders rather than erroring on nothing.
	if terms := body(t, h, "/terms"); !strings.Contains(terms, "<") {
		t.Error("the terms page broke with an empty scale")
	}
}
