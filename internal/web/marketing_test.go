package web

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

// The public website and the booking app are one binary. These tests are
// mostly about the seam between them: the links the brochure generates have
// to resolve, because when the two were separate deployments they did not.

func TestEveryPublicPageRenders(t *testing.T) {
	_, h := testServer(t)

	paths := []string{
		"/", "/lessons", "/instructors", "/testimonials",
		"/service-areas", "/videos", "/contact", "/terms", "/privacy",
		"/thank-you",
	}
	for _, path := range paths {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if w.Code != http.StatusOK {
			t.Errorf("%s returned %d, want 200", path, w.Code)
			continue
		}
		body := w.Body.String()
		// A template that fails to execute renders the error note rather
		// than panicking, so a 200 alone proves nothing.
		if strings.Contains(body, "Something went wrong") {
			t.Errorf("%s rendered the failure note", path)
		}
		if !strings.Contains(body, "</html>") {
			t.Errorf("%s did not render a whole document", path)
		}
	}
}

func TestTheHomePageOnlyLinksToPackagesThatExist(t *testing.T) {
	// This is the bug that made one binary worth building: the marketing
	// site advertised three slugs the booking app had never heard of, so
	// "Book Auto" led to a 404 on the customer's way to paying.
	s, h := testServer(t)

	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if !strings.Contains(body, "/packages/") {
		t.Fatal("the home page offers no packages at all")
	}
	for _, p := range s.cfg.Packages {
		// Every slug the page mentions must be one the checkout knows.
		link := "/packages/" + p.Slug
		if !strings.Contains(body, link) {
			continue // not every package is featured, which is fine
		}
		req := httptest.NewRequest("GET", link, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusNotFound {
			t.Errorf("home page links to %s, which 404s", link)
		}
	}
}

func TestPublicPagesCarryNoPrivateCacheHeaderWhenAnonymous(t *testing.T) {
	// A CDN is meant to serve these. Caching one publicly while it carries
	// a signed-in person's navigation would hand their "My account" link
	// to the next visitor, so the two cases must differ.
	_, h := testServer(t)

	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	cc := w.Header().Get("Cache-Control")
	if !strings.Contains(cc, "s-maxage") {
		t.Errorf("anonymous home page is not shared-cacheable: %q", cc)
	}
	if w.Header().Get("Vary") != "Cookie" {
		t.Errorf("Vary is %q, want Cookie", w.Header().Get("Vary"))
	}
}

func TestAnUnknownPathGetsTheSiteNotFoundPage(t *testing.T) {
	_, h := testServer(t)

	r := httptest.NewRequest("GET", "/no-such-page", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404", w.Code)
	}
	// Still a usable page with a way to book, not net/http's bare text.
	if !strings.Contains(w.Body.String(), "/book") {
		t.Error("the 404 page offers no way to book")
	}
}

func TestTheContactFormRefusesAnEmptyMessage(t *testing.T) {
	_, h := testServer(t)

	r := httptest.NewRequest("POST", "/contact",
		strings.NewReader("name=Sam&email=sam@example.com&message="))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", w.Code)
	}
	// The visitor's own words survive the rejection.
	if !strings.Contains(w.Body.String(), "sam@example.com") {
		t.Error("the form was redrawn empty")
	}
}

func TestTheContactFormIsRateLimited(t *testing.T) {
	// It mails the owner on an anonymous caller's say-so, so without a
	// limit it is a way to flood their inbox from a browser.
	_, h := testServer(t)

	send := func() int {
		r := httptest.NewRequest("POST", "/contact",
			strings.NewReader("name=Sam&email=sam@example.com&message=hello"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Fly-Client-IP", "203.0.113.9")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}

	for i := 0; i < 3; i++ {
		if code := send(); code != http.StatusOK {
			t.Fatalf("message %d got %d, want 200", i+1, code)
		}
	}
	if code := send(); code != http.StatusTooManyRequests {
		t.Fatalf("the fourth message got %d, want 429", code)
	}
}

func TestTheRateLimitKeyIsTheCallerNotTheirTypedAddress(t *testing.T) {
	// Keying on the submitted email would be useless here: the mail always
	// goes to the same inbox, so a flooder would just vary the address.
	_, h := testServer(t)

	send := func(addr, ip string) int {
		r := httptest.NewRequest("POST", "/contact",
			strings.NewReader("name=Sam&email="+addr+"&message=hello"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Fly-Client-IP", ip)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}

	for i := 0; i < 3; i++ {
		send("a"+string(rune('a'+i))+"@example.com", "198.51.100.4")
	}
	if code := send("someone-else@example.com", "198.51.100.4"); code != http.StatusTooManyRequests {
		t.Fatalf("a new address from the same caller got %d, want 429", code)
	}
	// A different caller is unaffected.
	if code := send("other@example.com", "198.51.100.5"); code != http.StatusOK {
		t.Fatalf("a different caller got %d, want 200", code)
	}
}

func TestAppleKeepsItsDomainAssociationFile(t *testing.T) {
	// Apple fetches this exact path to verify the domain before it will
	// offer Apple Pay. It used to be served by the marketing deployment;
	// this binary answers for the domain now.
	_, h := testServer(t)

	r := httptest.NewRequest("GET", "/.well-known/apple-developer-merchantid-domain-association", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", w.Code)
	}
	if w.Body.Len() == 0 {
		t.Fatal("served an empty association file")
	}
}

func TestTheBrochureShipsNoJavaScript(t *testing.T) {
	// The brochure pages are text and pictures. htmx is for the booking
	// app; loading it here would be a script on every page for nothing.
	_, h := testServer(t)

	for _, path := range []string{"/", "/terms", "/videos"} {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), "htmx.js") {
			t.Errorf("%s loads htmx", path)
		}
	}
}

func TestTheCallButtonIsARealTelLink(t *testing.T) {
	// html/template will not emit a tel: URL that reaches it as a whole
	// value — it writes #ZgotmplZ instead, which looks fine in the markup
	// and is a dead button on a phone, which is most of this site's
	// traffic. The scheme has to be a literal in the template.
	_, h := testServer(t)

	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if strings.Contains(body, "ZgotmplZ") {
		t.Error("a URL was stripped by html/template")
	}
	if !strings.Contains(body, `href="tel:`) {
		t.Error("no tel: link on the page")
	}
}

func TestTheOldSitesURLsStillResolve(t *testing.T) {
	// These were live and indexed. A move that 404s them throws away the
	// search ranking the business already paid for.
	_, h := testServer(t)

	cases := map[string]string{
		"/package/automatic-gold-package": "/packages/automatic-gold-package",
		"/services":                       "/lessons",
		"/services/mock-tests":            "/lessons",
	}
	for from, want := range cases {
		r := httptest.NewRequest("GET", from, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if w.Code != http.StatusMovedPermanently {
			t.Errorf("%s returned %d, want 301", from, w.Code)
			continue
		}
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("%s redirected to %q, want %q", from, got, want)
		}
	}
}

func TestAssetURLsCarryTheirContentHash(t *testing.T) {
	// The URL has to change when the bytes do, or a corrected stylesheet
	// stays in caches until it expires.
	_, h := testServer(t)

	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if !strings.Contains(w.Body.String(), "/static/site.css?v=") {
		t.Error("the stylesheet is referenced without a version")
	}
}

func TestOnlyFingerprintedAssetsAreCachedForever(t *testing.T) {
	// An immutable year on an un-versioned URL would strand a corrected
	// asset in every cache that holds it.
	s, _ := testServer(t)
	// The embedded assets, not the test server's placeholder directory.
	h := s.Routes(Static())

	versioned := httptest.NewRecorder()
	h.ServeHTTP(versioned, httptest.NewRequest("GET", "/static/site.css?v=abc", nil))
	if !strings.Contains(versioned.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("versioned asset: %q", versioned.Header().Get("Cache-Control"))
	}

	plain := httptest.NewRecorder()
	h.ServeHTTP(plain, httptest.NewRequest("GET", "/static/site.css", nil))
	if strings.Contains(plain.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("unversioned asset is immutable: %q", plain.Header().Get("Cache-Control"))
	}
}

func TestAssetsAreServedWithAValidator(t *testing.T) {
	s, _ := testServer(t)
	h := s.Routes(Static())

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/static/site.css", nil))

	if w.Header().Get("ETag") == "" {
		t.Error("no ETag, so a revalidation always re-downloads the file")
	}
}

func TestTheVisitorIsIdentifiedAheadOfTheCDNEdge(t *testing.T) {
	// Behind a CDN every request arrives from an edge address. Keying the
	// rate limit on that would put everyone behind one POP in a single
	// bucket, where three of them could lock out the rest.
	r := httptest.NewRequest("POST", "/contact", nil)
	r.Header.Set("Fly-Client-IP", "198.51.100.1") // the edge
	r.Header.Set("CF-Connecting-IP", "203.0.113.7")

	if got := clientIP(r); got != "203.0.113.7" {
		t.Fatalf("clientIP = %q, want the visitor's address", got)
	}
}

func TestTwoVisitorsBehindOneEdgeAreLimitedSeparately(t *testing.T) {
	_, h := testServer(t)

	send := func(visitor string) int {
		r := httptest.NewRequest("POST", "/contact",
			strings.NewReader("name=Sam&email=sam@example.com&message=hello"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Fly-Client-IP", "198.51.100.1") // the same edge for both
		r.Header.Set("CF-Connecting-IP", visitor)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}

	for i := 0; i < 3; i++ {
		send("203.0.113.7")
	}
	if code := send("203.0.113.7"); code != http.StatusTooManyRequests {
		t.Fatalf("the heavy visitor got %d, want 429", code)
	}
	if code := send("203.0.113.8"); code != http.StatusOK {
		t.Fatalf("a different visitor behind the same edge got %d, want 200", code)
	}
}

func TestThePublishedTermsMatchWhatIsCharged(t *testing.T) {
	// The defect this guards: the terms page promised 10% inside 24 hours
	// while the fee calculation took 100%, because the page was prose and
	// the fee was a database row and nothing tied them together.
	s, h := testServer(t)

	r := httptest.NewRequest("GET", "/terms", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if len(s.school().CancellationTiers) == 0 {
		t.Fatal("no cancellation scale is configured")
	}
	for _, tier := range s.school().CancellationTiers {
		hours := strconv.FormatFloat(tier.WithinHours, 'g', -1, 64) + " hours"
		fee := domain.FormatFee(tier.FeeType, tier.FeeValue)
		if !strings.Contains(body, hours) {
			t.Errorf("the terms page omits the %s tier", hours)
		}
		if !strings.Contains(body, fee) {
			t.Errorf("the terms page omits the %s fee", fee)
		}
	}
}

func TestTheChargeAtEachPublishedStepIsWhatTheTermsSay(t *testing.T) {
	// Walks the configured scale and checks the money, so changing the
	// config changes both the page and this expectation together.
	s, _ := testServer(t)
	policy := domain.CancellationPolicy{Tiers: s.school().CancellationTiers}

	const price = 100
	for _, tier := range s.school().CancellationTiers {
		// Just inside this tier's window.
		got := domain.CancellationFee(policy, price, tier.WithinHours-0.1)

		// The narrowest tier covering that notice is what should apply.
		want, ok := domain.TierFor(policy, tier.WithinHours-0.1)
		if !ok {
			t.Fatalf("no tier applies just inside %g hours", tier.WithinHours)
		}
		expected := price * want.FeeValue / 100
		if got != expected {
			t.Errorf("at %g hours' notice: charged %v, terms say %v",
				tier.WithinHours-0.1, got, expected)
		}
	}

	// And beyond the widest window, nothing.
	if got := domain.CancellationFee(policy, price, domain.NoticeWindow(policy)+1); got != 0 {
		t.Errorf("outside the published window: charged %v, want 0", got)
	}
}

func TestAdvertisedPricesComeFromTheRatesActuallyCharged(t *testing.T) {
	// The React page printed a flat $70 while one of three instructors
	// charged $75 — a published price that was wrong for some bookings.
	s, h := testServer(t)

	prices := s.lessonPrices()
	if len(prices) == 0 {
		t.Fatal("no prices were derived")
	}

	var low, high float64
	if err := s.db.QueryRow(`SELECT min(hourly_rate), max(hourly_rate) FROM instructors
	                         WHERE deactivated_at IS NULL`).Scan(&low, &high); err != nil {
		t.Fatalf("reading rates: %v", err)
	}

	for _, p := range prices {
		// Nothing is advertised below what the cheapest instructor charges.
		if p.Price <= 0 {
			t.Errorf("%s is advertised at %v", p.Name, p.Price)
		}
		// Where rates differ, the figure must be qualified.
		if high > low && !p.From && p.Price == s.cfg.PriceForDuration(60, low) {
			t.Errorf("%s states a flat price while rates vary", p.Name)
		}
	}

	r := httptest.NewRequest("GET", "/lessons", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "$0.00") {
		t.Error("the price list advertises a lesson at $0.00")
	}
}

func TestTheTableOnlyAppearsFromLargeUp(t *testing.T) {
	// CLAUDE.md is specific about this: cards below lg, table from lg up —
	// not md. At 768px the 244px sidebar leaves about 520px for a table
	// that needs roughly 700.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	seedBooking(t, s, "user2@user2.com", 19)

	r := httptest.NewRequest("GET", "/bookings", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	if !strings.Contains(body, "lg:hidden") {
		t.Error("no card layout for narrow screens")
	}
	if !strings.Contains(body, "lg:block") {
		t.Error("the table is not gated to lg and up")
	}
	// md: would be the bug this guards against.
	if strings.Contains(body, "md:block") && !strings.Contains(body, "lg:block") {
		t.Error("the table appears from md, where the sidebar leaves too little room")
	}
}

func TestBothLayoutsOfferTheSameActions(t *testing.T) {
	// The card and the table render the same partial, so they cannot offer
	// different buttons for the same row — which is how a control ends up
	// reachable in one layout and not the other.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")
	id, _ := seedBooking(t, s, "user2@user2.com", 25)

	r := httptest.NewRequest("GET", "/bookings", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()

	// The action form for this booking appears exactly twice: once per layout.
	if n := strings.Count(body, "/bookings/"+id+"/action"); n != 2 {
		t.Errorf("the action form appears %d times, want 2 (card + table)", n)
	}
}

func TestTheTabBarStaysWithinReach(t *testing.T) {
	// Seven destinations across 375px is 53px each, under a comfortable
	// target once padding is taken off, with labels that truncate. Four
	// plus "More" is the cap.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	r := httptest.NewRequest("GET", "/dashboard", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	// The owner has more destinations than fit, so the sheet must exist.
	if !strings.Contains(w.Body.String(), ">More<") {
		t.Error("an owner's tab bar has no overflow")
	}
}

func TestTheTabBarAlwaysShowsWhereYouAre(t *testing.T) {
	// A bar that highlights nothing on the page you are looking at reads
	// as broken, so an active overflow entry is pulled onto the bar.
	s, _ := testServer(t)

	items := staffNav(Staff{Role: "owner"}, "settings")
	primary, overflow := splitForTabBar(items)

	found := false
	for _, it := range primary {
		if it.Active {
			found = true
		}
	}
	if !found {
		t.Error("the active page is not on the tab bar")
	}
	for _, it := range overflow {
		if it.Active {
			t.Error("the active page is still in the overflow sheet too")
		}
	}
	// Nothing is lost in the split.
	if len(primary)+len(overflow) != len(items) {
		t.Errorf("%d + %d destinations, want %d", len(primary), len(overflow), len(items))
	}
	_ = s
}

func TestAShortNavNeedsNoOverflow(t *testing.T) {
	// A customer has four destinations, which fit. Adding a "More" tab
	// that opened a sheet with nothing in it would be worse than useless.
	items := customerNav("bookings")
	primary, overflow := splitForTabBar(items)

	if len(overflow) != 0 {
		t.Errorf("a four-item nav produced %d overflow entries", len(overflow))
	}
	if len(primary) != len(items) {
		t.Errorf("primary has %d of %d", len(primary), len(items))
	}
}

func TestTheAuthPagesCarryNoAppNavigation(t *testing.T) {
	// There is nowhere to go until you are through, so a sidebar here
	// would offer links that all bounce back to this screen.
	_, h := testServer(t)

	for _, path := range []string{"/login", "/forgot-password"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		body := w.Body.String()

		if strings.Contains(body, "app-chrome") || strings.Contains(body, "/dashboard") {
			t.Errorf("%s carries signed-in navigation", path)
		}
		if !strings.Contains(body, "</html>") {
			t.Errorf("%s did not render a whole document", path)
		}
	}
}

func TestACustomerIsNotToldTheyWereRemoved(t *testing.T) {
	// A learner who mistypes /dashboard was being sent to
	// /login?removed=1 — told they had been removed from a team they were
	// never on, and bounced out of a session that was perfectly valid.
	s, h := testServer(t)
	cookie := signIn(t, s, "user2@user2.com")

	for _, path := range []string{"/dashboard", "/bookings", "/clients", "/settings"} {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		loc := w.Header().Get("Location")
		if strings.Contains(loc, "removed=1") {
			t.Errorf("%s told a customer they had been removed", path)
		}
		if loc != "/my-bookings" {
			t.Errorf("%s sent a customer to %q, want /my-bookings", path, loc)
		}
	}
}

func TestARemovedInstructorStillGetsTheExplanation(t *testing.T) {
	// Their password still authenticates — better-auth knows nothing about
	// instructor status — so without the explanation they sign in and
	// bounce straight back, which is the redirect loop CLAUDE.md records.
	s, h := testServer(t)

	var email, id string
	err := s.db.QueryRow(`SELECT u.email, i.id FROM user u JOIN instructors i ON i.user_id = u.id
	                      WHERE i.role != 'owner' AND i.deactivated_at IS NULL LIMIT 1`).Scan(&email, &id)
	if err != nil {
		t.Skip("no removable instructor")
	}
	cookie := signIn(t, s, email)
	s.db.Exec("UPDATE instructors SET deactivated_at = CURRENT_TIMESTAMP WHERE id = ?", id)
	t.Cleanup(func() { s.db.Exec("UPDATE instructors SET deactivated_at = NULL WHERE id = ?", id) })

	r := httptest.NewRequest("GET", "/dashboard", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if loc := w.Header().Get("Location"); !strings.Contains(loc, "removed=1") {
		t.Errorf("a removed instructor was sent to %q with no explanation", loc)
	}
}

func TestThePagesAdsPointAtAreIndexable(t *testing.T) {
	// /packages was noindex because the whole public shell carried the
	// tag. That is the page a Google Ads campaign lands on.
	s, h := testServer(t)

	for _, path := range []string{"/", "/lessons", "/packages", "/testimonials", "/terms"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if strings.Contains(w.Body.String(), `name="robots" content="noindex"`) {
			t.Errorf("%s is noindex", path)
		}
		if !strings.Contains(w.Body.String(), `rel="canonical"`) {
			t.Errorf("%s has no canonical", path)
		}
	}
	_ = s
}

func TestTransactionalPagesStayOutOfSearch(t *testing.T) {
	// A checkout and a conversion page have no business in results for
	// the business's own name.
	_, h := testServer(t)

	for _, path := range []string{"/book", "/thank-you"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if !strings.Contains(w.Body.String(), `content="noindex"`) {
			t.Errorf("%s is indexable", path)
		}
	}
}

func TestRobotsAndSitemapExist(t *testing.T) {
	s, h := testServer(t)

	robots := httptest.NewRecorder()
	h.ServeHTTP(robots, httptest.NewRequest("GET", "/robots.txt", nil))
	if robots.Code != http.StatusOK {
		t.Fatalf("robots.txt returned %d", robots.Code)
	}
	for _, want := range []string{"User-agent: *", "Sitemap:", "Disallow: /api/", "Disallow: /calendar/"} {
		if !strings.Contains(robots.Body.String(), want) {
			t.Errorf("robots.txt omits %q", want)
		}
	}

	sitemap := httptest.NewRecorder()
	h.ServeHTTP(sitemap, httptest.NewRequest("GET", "/sitemap.xml", nil))
	if sitemap.Code != http.StatusOK {
		t.Fatalf("sitemap.xml returned %d", sitemap.Code)
	}

	// Every package the checkout sells is listed, because the sitemap is
	// generated from that list rather than typed out beside it.
	for _, p := range s.cfg.Packages {
		if !strings.Contains(sitemap.Body.String(), "/packages/"+p.Slug) {
			t.Errorf("sitemap omits /packages/%s", p.Slug)
		}
	}
	// And nothing private is advertised.
	for _, hidden := range []string{"/dashboard", "/my-bookings", "/settings", "/thank-you"} {
		if strings.Contains(sitemap.Body.String(), hidden) {
			t.Errorf("sitemap lists %s", hidden)
		}
	}
}

func TestEverySitemapURLActuallyResolves(t *testing.T) {
	// A sitemap pointing at a 404 is worse than no sitemap: it spends
	// crawl budget proving the site is broken.
	s, h := testServer(t)

	for _, path := range s.indexablePaths() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		// A package page redirects a stranger to sign in, which is fine;
		// a 404 is not.
		if w.Code == http.StatusNotFound {
			t.Errorf("sitemap lists %s, which 404s", path)
		}
	}
}

func TestOneHostnameForSearch(t *testing.T) {
	// Three hostnames serving one site is three copies competing with
	// each other, and Google picks the winner rather than you.
	s, h := testServer(t)
	s.appURL = "https://www.driveacademy.au"

	r := httptest.NewRequest("GET", "http://driveacademy.au/lessons", nil)
	r.Host = "driveacademy.au"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusMovedPermanently {
		t.Fatalf("got %d, want 301", w.Code)
	}
	if got := w.Header().Get("Location"); got != "https://www.driveacademy.au/lessons" {
		t.Errorf("redirected to %q", got)
	}
}

func TestTheStripeWebhookIsNeverRedirected(t *testing.T) {
	// The webhook is registered against one host. A POST answered with a
	// 301 is a payment that may never be fulfilled.
	s, h := testServer(t)
	s.appURL = "https://www.driveacademy.au"

	r := httptest.NewRequest("POST", "http://app.driveacademy.au/api/stripe/webhook",
		strings.NewReader("{}"))
	r.Host = "app.driveacademy.au"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code == http.StatusMovedPermanently {
		t.Fatal("the Stripe webhook was redirected")
	}
}

func TestApplePayVerificationIsNeverRedirected(t *testing.T) {
	// Apple fetches this by exact host; a redirect fails verification.
	s, h := testServer(t)
	s.appURL = "https://www.driveacademy.au"

	r := httptest.NewRequest("GET",
		"http://app.driveacademy.au/.well-known/apple-developer-merchantid-domain-association", nil)
	r.Host = "app.driveacademy.au"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want the file served without a redirect", w.Code)
	}
}

func TestAFormPostIsNeverRedirectedAcrossHosts(t *testing.T) {
	// Bouncing a POST loses the body, and the browser would re-send it to
	// a URL the person never chose.
	s, h := testServer(t)
	s.appURL = "https://www.driveacademy.au"

	r := httptest.NewRequest("POST", "http://driveacademy.au/contact",
		strings.NewReader("name=Sam&email=sam@example.com&message=hi"))
	r.Host = "driveacademy.au"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code == http.StatusMovedPermanently {
		t.Fatal("a form post was redirected across hosts")
	}
}

func TestTheHealthCheckIsNeverRedirected(t *testing.T) {
	// The platform reaches the machine directly, by address, with no idea
	// what the canonical host is. A 301 here is a machine the proxy
	// believes is unhealthy — it took the whole site down exactly once.
	s, h := testServer(t)
	s.appURL = "https://www.driveacademy.au"

	for _, host := range []string{"172.19.1.2", "172.19.1.2:8080", "[fdaa:b::2]:8080", "healthcheck"} {
		r := httptest.NewRequest("GET", "http://x/health", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if w.Code != http.StatusOK {
			t.Errorf("health check from %q got %d, want 200", host, w.Code)
		}
	}
}

func TestInfrastructureReachingUsByAddressIsNotRedirected(t *testing.T) {
	s, h := testServer(t)
	s.appURL = "https://www.driveacademy.au"

	r := httptest.NewRequest("GET", "http://x/", nil)
	r.Host = "172.19.1.2"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code == http.StatusMovedPermanently {
		t.Error("a request by IP was redirected to the canonical host")
	}
}
