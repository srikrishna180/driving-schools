package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// teach sets what an instructor can teach in, and returns their id.
func teach(t *testing.T, s *Server, name, list string) string {
	t.Helper()
	var id string
	if err := s.db.QueryRow(`SELECT id FROM instructors WHERE name = ?`, name).Scan(&id); err != nil {
		t.Fatalf("finding %s: %v", name, err)
	}
	if _, err := s.db.Exec(`UPDATE instructors SET transmissions = ? WHERE id = ?`, list, id); err != nil {
		t.Fatalf("setting transmissions for %s: %v", name, err)
	}
	t.Cleanup(func() {
		s.db.Exec(`UPDATE instructors SET transmissions = NULL WHERE id = ?`, id)
	})
	return id
}

func body(t *testing.T, h http.Handler, url string) string {
	t.Helper()
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", url, nil))
	return rr.Body.String()
}

// An instructor teaches in the car they own, so the gearbox decides who
// can take the booking — not just what gets written on it.
func TestTheBookingPageOffersOnlyInstructorsWhoTeachThatGearbox(t *testing.T) {
	s, h := testServer(t)
	autoOnly := teach(t, s, "Olive Owner", "automatic")
	manualOnly := teach(t, s, "Ivan Instructor", "manual")
	both := teach(t, s, "Ingrid Second", "automatic,manual")

	manual := body(t, h, "/book?transmission=manual")
	if strings.Contains(manual, autoOnly) {
		t.Error("an automatic-only instructor was offered for a manual lesson")
	}
	if !strings.Contains(manual, manualOnly) || !strings.Contains(manual, both) {
		t.Error("someone who teaches manual was left off the manual page")
	}

	auto := body(t, h, "/book?transmission=automatic")
	if strings.Contains(auto, manualOnly) {
		t.Error("a manual-only instructor was offered for an automatic lesson")
	}
	if !strings.Contains(auto, autoOnly) || !strings.Contains(auto, both) {
		t.Error("someone who teaches automatic was left off the automatic page")
	}

	// Arriving with nothing chosen is the same as choosing the first
	// gearbox the school offers. Most learners want an automatic and
	// the rest know to change it, so the page starts somewhere real
	// rather than asking everybody a question only some of them have.
	fresh := body(t, h, "/book")
	if strings.Contains(fresh, manualOnly) {
		t.Error("a manual-only instructor was offered on a page defaulting to automatic")
	}
	if !strings.Contains(fresh, autoOnly) || !strings.Contains(fresh, both) {
		t.Error("an automatic instructor was left off the default page")
	}
	if !strings.Contains(fresh, "transmission=manual") {
		t.Error("there is no way to switch to manual from the default page")
	}
}

// The booking page only links to instructors who can teach the choice,
// but it gets there by a link, and a link can be edited. The confirm step
// has to refuse it too, or a hand-made URL books a manual lesson with
// somebody who drives an automatic and the learner finds out on the kerb.
func TestConfirmRefusesAGearboxTheInstructorCannotTeach(t *testing.T) {
	s, h := testServer(t)
	autoOnly := teach(t, s, "Olive Owner", "automatic")
	manualOnly := teach(t, s, "Ivan Instructor", "manual")

	url := func(instructor, tx string) string {
		return "/book/confirm?instructor=" + instructor +
			"&minutes=60&start=2097-03-05T10:00&transmission=" + tx
	}

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", url(autoOnly, "manual"), nil))
	if rr.Code == http.StatusOK {
		t.Error("confirm allowed a manual lesson with an automatic-only instructor")
	}

	ok := httptest.NewRecorder()
	h.ServeHTTP(ok, httptest.NewRequest("GET", url(manualOnly, "manual"), nil))
	if ok.Code != http.StatusOK {
		t.Errorf("confirm refused a manual lesson with a manual instructor: %d", ok.Code)
	}
}

// A value this school does not offer is dropped rather than stored. The
// page builds the link, but anybody can type one, and an invented gearbox
// would end up on the booking and in the confirmation email.
func TestAnUnknownGearboxIsIgnored(t *testing.T) {
	s, h := testServer(t)
	id := teach(t, s, "Olive Owner", "automatic")

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET",
		"/book/confirm?instructor="+id+"&minutes=60&start=2097-03-05T10:00&transmission=hovercraft", nil))

	if rr.Code != http.StatusOK {
		t.Fatalf("an unknown value should be ignored, not an error: %d", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "hovercraft") {
		t.Error("an invented transmission reached the page")
	}
}

// An instructor nobody has configured yet must stay bookable. Every row
// predating this feature is empty, and so is every clone that does not
// teach driving — reading empty as "teaches nothing" would empty the
// calendar on the day it shipped.
func TestAnUnconfiguredInstructorIsStillBookable(t *testing.T) {
	s, h := testServer(t)
	var id string
	s.db.QueryRow(`SELECT id FROM instructors WHERE name = 'Priya Raman'`).Scan(&id)

	for _, tx := range []string{"manual", "automatic"} {
		if !strings.Contains(body(t, h, "/book?transmission="+tx), id) {
			t.Errorf("an instructor with no transmissions set vanished from the %s page", tx)
		}
	}
}

// The choice has to survive every link on the page. A link that drops it
// lands a learner who asked for manual back on the automatic calendar,
// quietly, and the next thing they pick is the wrong car.
//
// The gearbox picker's own chips are the exception: switching is what
// they are for. So the rule is that every booking link carries SOME
// transmission, not that they all carry the same one.
func TestNoLinkOnThePageDropsTheChoice(t *testing.T) {
	_, h := testServer(t)
	page := body(t, h, "/book?transmission=manual&date=2097-03-05")

	if !strings.Contains(page, "transmission=manual") {
		t.Fatal("the page did not carry the choice at all")
	}

	var checked int
	for _, href := range hrefs(page) {
		// Links that already carry booking state — an instructor, a
		// length, a month, a slot. A bare "/book" in the navbar is a
		// fresh start and is meant to carry nothing.
		if !strings.HasPrefix(href, "/book") || !strings.Contains(href, "?") {
			continue
		}
		checked++
		if !strings.Contains(href, "transmission=") {
			t.Errorf("link %q dropped the transmission", href)
		}
	}
	if checked == 0 {
		t.Fatal("found no booking links to check; the test is not testing anything")
	}
}

// The confirm page is the other half of the journey, and the first
// version of this feature got it wrong: the gearbox arrived on the link,
// was shown in the summary, and was then left off the form. A learner
// read "Automatic" on screen and the booking was stored with nothing, so
// the instructor found out which car to bring by asking.
//
// Checks the form the page actually submits, not just the links into it.
func TestTheConfirmPageSubmitsTheChoiceItDisplays(t *testing.T) {
	s, h := testServer(t)
	id := teach(t, s, "Olive Owner", "automatic")

	page := body(t, h, "/book/confirm?instructor="+id+
		"&minutes=60&start=2097-03-05T10:00&transmission=automatic")

	if !strings.Contains(page, "Automatic") {
		t.Fatal("the confirm page did not show the chosen transmission")
	}
	var forms int
	for _, action := range formActions(page) {
		if !strings.Contains(action, "/book/confirm") {
			continue
		}
		forms++
		if !strings.Contains(action, "transmission=automatic") {
			t.Errorf("the confirm form posts to %q, dropping the transmission "+
				"the page just showed", action)
		}
	}
	if forms == 0 {
		t.Fatal("found no confirm form to check")
	}
}

// formActions pulls every form action and hx-post out of rendered HTML.
func formActions(page string) []string {
	var out []string
	for _, attr := range []string{`action="`, `hx-post="`} {
		rest := page
		for {
			i := strings.Index(rest, attr)
			if i < 0 {
				break
			}
			rest = rest[i+len(attr):]
			j := strings.Index(rest, `"`)
			if j < 0 {
				break
			}
			out = append(out, rest[:j])
			rest = rest[j:]
		}
	}
	return out
}

// hrefs pulls every href out of rendered HTML.
func hrefs(page string) []string {
	var out []string
	rest := page
	for {
		i := strings.Index(rest, `href="`)
		if i < 0 {
			return out
		}
		rest = rest[i+6:]
		j := strings.Index(rest, `"`)
		if j < 0 {
			return out
		}
		out = append(out, rest[:j])
		rest = rest[j:]
	}
}
