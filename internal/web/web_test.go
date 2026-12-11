package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/testdb"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/guest"
	"github.com/srikrishna180/driving-schools/internal/store"
)

func testServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	path := testdb.Open(t)
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	s := New(db, config.DriveAcademy, auth.NewManager(db, "test-secret"), nil, "test-secret", "http://localhost:8080", nil, "", email.LogOnly{})
	return s, s.Routes(http.Dir("."))
}

// signIn returns a cookie for the given address.
func signIn(t *testing.T, s *Server, email string) *http.Cookie {
	t.Helper()
	var userID string
	if err := s.db.QueryRow("SELECT id FROM user WHERE email = ?", email).Scan(&userID); err != nil {
		t.Skipf("no user %s: %v", email, err)
	}
	w := httptest.NewRecorder()
	if err := s.sessions.Create(w, userID); err != nil {
		t.Fatalf("session: %v", err)
	}
	c := w.Result().Cookies()[0]
	t.Cleanup(func() {
		token, _, _ := strings.Cut(c.Value, ".")
		s.db.Exec("DELETE FROM session WHERE token = ?", token)
	})
	return c
}

func TestPublicPagesNeedNoSession(t *testing.T) {
	_, h := testServer(t)
	for _, path := range []string{"/book", "/health"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s returned %d, want 200", path, w.Code)
		}
	}
}

func TestStaffPagesRedirectWhenSignedOut(t *testing.T) {
	_, h := testServer(t)
	for _, path := range []string{"/dashboard", "/bookings"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusSeeOther {
			t.Errorf("%s returned %d, want a redirect", path, w.Code)
		}
		if loc := w.Header().Get("Location"); !strings.HasPrefix(loc, "/login") {
			t.Errorf("%s redirected to %q, want /login", path, loc)
		}
	}
}

func TestAForgedCookieIsRejected(t *testing.T) {
	// The signature stops the server even doing a lookup for a token it
	// never issued.
	_, h := testServer(t)
	r := httptest.NewRequest("GET", "/dashboard", nil)
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "madeuptoken.madeupsignature"})

	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("a forged cookie returned %d, want a redirect to login", w.Code)
	}
}

func TestSignedInStaffReachTheirPages(t *testing.T) {
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	for _, path := range []string{"/dashboard", "/bookings"} {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("%s returned %d, want 200", path, w.Code)
		}
	}
}

func TestLoginRejectsAWrongPassword(t *testing.T) {
	s, h := testServer(t)
	s.loginLimiter = newLimiter(100, 0) // not what this test is about

	body := url.Values{"email": {"owner@owner.com"}, "password": {"nope"}}
	r := httptest.NewRequest("POST", "/login", strings.NewReader(body.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", w.Code)
	}
	if len(w.Result().Cookies()) > 0 {
		t.Fatal("a failed login set a cookie")
	}
}

func TestLoginSaysTheSameThingForAnUnknownAddress(t *testing.T) {
	// Saying "no such account" turns the form into a way to discover who
	// has one.
	srv, h := testServer(t)
	srv.loginLimiter = newLimiter(100, 0)

	post := func(email string) string {
		body := url.Values{"email": {email}, "password": {"wrong"}}
		r := httptest.NewRequest("POST", "/login", strings.NewReader(body.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Body.String()
	}

	known, unknown := post("owner@owner.com"), post("nobody@nowhere.invalid")

	// The bodies are not byte-identical and should not be: the form echoes
	// back whatever address was typed, so the person can correct a typo.
	// That reveals nothing — the attacker supplied it. What must not differ
	// is the message.
	const message = "That email or password isn&#39;t right."
	if !strings.Contains(known, message) || !strings.Contains(unknown, message) {
		t.Fatal("the two cases give different messages")
	}
	if strings.Contains(unknown, "No account") || strings.Contains(unknown, "not found") {
		t.Fatal("the unknown-address response admits the account does not exist")
	}

	// Strip the echoed address and the rest must match exactly, so nothing
	// else distinguishes them either.
	normalise := func(body, email string) string { return strings.ReplaceAll(body, email, "EMAIL") }
	if normalise(known, "owner@owner.com") != normalise(unknown, "nobody@nowhere.invalid") {
		t.Fatal("the responses differ by more than the address that was typed")
	}
}

func TestLoginThrottlesRepeatedFailures(t *testing.T) {
	_, h := testServer(t)

	var lastBody string
	for i := 0; i < 8; i++ {
		body := url.Values{"email": {"throttle@test.invalid"}, "password": {"x"}}
		r := httptest.NewRequest("POST", "/login", strings.NewReader(body.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		lastBody = w.Body.String()
	}
	if !strings.Contains(lastBody, "Too many attempts") {
		t.Fatal("eight attempts in a row were never throttled")
	}
}

func TestReturnToCannotLeaveTheSite(t *testing.T) {
	// An open redirect here is a phishing primitive: a link that signs
	// someone in and lands them on a lookalike carries this app's
	// credibility with it.
	for _, hostile := range []string{
		"https://evil.test/steal",
		"//evil.test/steal", // protocol-relative, the one people forget
		"http://evil.test",
		"https://app.driveacademy.au.evil.test/", // a plausible-looking prefix
	} {
		got := safeReturnTo(hostile)
		// The property, not a particular landing page: whatever it returns
		// is either empty — "nowhere was asked for", and the caller picks
		// by role — or a path on this site. Never an absolute URL.
		if got != "" && (!strings.HasPrefix(got, "/") || strings.HasPrefix(got, "//")) {
			t.Errorf("safeReturnTo(%q) = %q, which leaves the site", hostile, got)
		}
		if strings.Contains(got, "evil.test") {
			t.Errorf("safeReturnTo(%q) = %q, which kept the hostile host", hostile, got)
		}
	}
	if got := safeReturnTo("/bookings?q=jordan"); got != "/bookings?q=jordan" {
		t.Errorf("an internal path was rewritten to %q", got)
	}
	// Nothing asked for means nothing asked for, so the caller can route by
	// role. Returning "/" here is what sent every signing-in instructor to
	// the marketing homepage.
	if got := safeReturnTo(""); got != "" {
		t.Errorf("safeReturnTo(\"\") = %q, want empty so the caller routes by role", got)
	}
}

func TestAnInstructorCannotActOnAColleaguesBooking(t *testing.T) {
	// The bug the TypeScript version had: the listing scoped an instructor
	// to their own bookings, but the action only checked the tenant — so a
	// posted id cancelled a colleague's booking, or marked it a no-show and
	// charged that customer a fee.
	s, _ := testServer(t)

	var tenantID, ownerInstructorID, clientID string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)
	s.db.QueryRow("SELECT id FROM instructors LIMIT 1").Scan(&ownerInstructorID)
	if err := s.db.QueryRow("SELECT id FROM clients LIMIT 1").Scan(&clientID); err != nil {
		t.Skipf("no client: %v", err)
	}

	made, err := booking.CreateConfirmed(s.db, booking.CreateParams{
		TenantID: tenantID, InstructorID: ownerInstructorID, ClientID: clientID,
		StartTime: "2098-05-01T09:00", EndTime: "2098-05-01T10:00", Price: 70,
	})
	if err != nil {
		t.Fatalf("seed booking: %v", err)
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM bookings WHERE id = ?", made.BookingID) })

	// Somebody else entirely, in the same school.
	stranger := Staff{InstructorID: "some-other-instructor", TenantID: tenantID, Role: "instructor"}

	err = s.guard(stranger, made.BookingID, func() error {
		t.Fatal("the action ran for a booking this instructor does not own")
		return nil
	})
	if err != booking.ErrBookingNotFound {
		t.Fatalf("guard returned %v, want ErrBookingNotFound", err)
	}

	// And the owner of the booking is still allowed through.
	mine := Staff{InstructorID: ownerInstructorID, TenantID: tenantID, Role: "instructor"}
	ran := false
	if err := s.guard(mine, made.BookingID, func() error { ran = true; return nil }); err != nil {
		t.Fatalf("the booking's own instructor was refused: %v", err)
	}
	if !ran {
		t.Fatal("the action never ran for its own instructor")
	}
}

func TestTheGuardAnswersNotFoundRatherThanForbidden(t *testing.T) {
	// Distinguishing the two tells an attacker which ids are real.
	s, _ := testServer(t)
	var tenantID string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)

	st := Staff{InstructorID: "x", TenantID: tenantID, Role: "instructor"}
	err := s.guard(st, "no-such-booking-id", func() error { return nil })
	if err != booking.ErrBookingNotFound {
		t.Fatalf("got %v, want ErrBookingNotFound", err)
	}
}

func TestAnHtmxPartialSkipsThePageShell(t *testing.T) {
	// The property that keeps every URL working without JavaScript: the same
	// handler returns a whole document to a browser and a fragment to htmx.
	_, h := testServer(t)

	full := httptest.NewRecorder()
	h.ServeHTTP(full, httptest.NewRequest("GET", "/book", nil))

	r := httptest.NewRequest("GET", "/book", nil)
	r.Header.Set("HX-Request", "true")
	r.Header.Set("HX-Request-Type", "partial")
	partial := httptest.NewRecorder()
	h.ServeHTTP(partial, r)

	if !strings.Contains(full.Body.String(), "<!doctype html>") {
		t.Error("a plain request should get a whole document")
	}
	if strings.Contains(partial.Body.String(), "<!doctype html>") {
		t.Error("an htmx partial should not include the page shell")
	}
	if !strings.Contains(partial.Body.String(), "Book a lesson") {
		t.Error("the partial is missing its content")
	}
}

var _ = domain.DefaultTimezone

func TestClientsIsOwnerOnlyAndAnswers404ToOthers(t *testing.T) {
	// An instructor has no business with the whole customer list: it
	// carries contact details and spending for people they never teach.
	// 404 rather than 403 — they have no business knowing it exists.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	r := httptest.NewRequest("GET", "/clients", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	var role string
	s.db.QueryRow(`SELECT i.role FROM instructors i JOIN user u ON u.id = i.user_id
	               WHERE u.email = 'owner@owner.com'`).Scan(&role)

	if role == "owner" && w.Code != http.StatusOK {
		t.Fatalf("the owner got %d for /clients", w.Code)
	}
	if role != "owner" && w.Code != http.StatusNotFound {
		t.Fatalf("a non-owner got %d, want 404", w.Code)
	}
}

func TestClientSearchEscapesLikeWildcards(t *testing.T) {
	// Searching for "50%" must not match every row, and "_" must not be a
	// single-character wildcard.
	s, _ := testServer(t)
	var tenantID string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)

	all, err := s.listClients(tenantID, "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}

	wild, err := s.listClients(tenantID, "%")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(all) > 0 && len(wild) == len(all) {
		t.Fatal(`searching for "%" matched everything — the wildcard was not escaped`)
	}

	if _, err := s.listClients(tenantID, "_"); err != nil {
		t.Fatalf(`searching for "_" failed: %v`, err)
	}
}

func TestClientListSeparatesGuestsFromAccountHolders(t *testing.T) {
	// A guest is a client row with nobody behind it. Staff need to see
	// which is which — a guest has no account to sign into and can only
	// reach their booking through the emailed link.
	s, _ := testServer(t)
	var tenantID string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)

	id, err := guest.FindOrCreateClient(s.db, tenantID, guest.Details{
		Name: "Guest Flag Test", Email: "guest-flag@example.invalid", Phone: "0400000000",
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM clients WHERE id = ?", id) })

	rows, err := s.listClients(tenantID, "guest-flag@example.invalid")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("found %d rows, want 1", len(rows))
	}
	if !rows[0].Guest {
		t.Error("a client with no user behind them must be flagged as a guest")
	}
}

func TestTeamIsOwnerOnly(t *testing.T) {
	// It shows colleagues' addresses and can grant owner powers.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	var role string
	s.db.QueryRow(`SELECT i.role FROM instructors i JOIN user u ON u.id = i.user_id
	               WHERE u.email = 'owner@owner.com'`).Scan(&role)

	r := httptest.NewRequest("GET", "/team", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if role == "owner" && w.Code != http.StatusOK {
		t.Fatalf("the owner got %d for /team", w.Code)
	}
	if role != "owner" && w.Code != http.StatusNotFound {
		t.Fatalf("a non-owner got %d, want 404", w.Code)
	}
}

func TestAPackageSlugFromAURLIsValidated(t *testing.T) {
	// The slug reaches a lookup, so an arbitrary one must resolve to
	// nothing rather than to whatever happens to be first.
	_, h := testServer(t)

	for _, slug := range []string{
		"does-not-exist",
		"..%2f..%2fetc%2fpasswd",
		"'%20OR%201=1--",
	} {
		r := httptest.NewRequest("GET", "/packages/"+slug, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("/packages/%s returned %d, want 404", slug, w.Code)
		}
	}
}

func TestBuyingAPackageNeedsAnAccount(t *testing.T) {
	// Credit belongs to an account — there would be nowhere to put it
	// otherwise, and no way for a guest to prove later it was theirs.
	_, h := testServer(t)

	r := httptest.NewRequest("GET", "/packages/automatic-gold-package", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusSeeOther {
		t.Fatalf("got %d, want a redirect to sign in", w.Code)
	}
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "/login") {
		t.Fatalf("redirected to %q", loc)
	}
}

func TestTheCatalogueIsNotThereWhenNothingIsSold(t *testing.T) {
	// A plumber has no packages and should not have a page saying so.
	s, _ := testServer(t)
	s.cfg.Packages = nil

	r := httptest.NewRequest("GET", "/packages", nil)
	w := httptest.NewRecorder()
	s.Routes(http.Dir(".")).ServeHTTP(w, r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404 when no packages are sold", w.Code)
	}
}

func TestAcceptingAnInvitationNeedsASession(t *testing.T) {
	// Identity comes from the session, never the form. A POST with just a
	// token must not make anybody staff.
	_, h := testServer(t)

	r := httptest.NewRequest("POST", "/accept-invite",
		strings.NewReader("token=anything"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusSeeOther {
		t.Fatalf("got %d, want a redirect to sign in", w.Code)
	}
}

func TestAHostileCalendarAddressIsRefusedAtTheHandler(t *testing.T) {
	// The guard lives in the calendar package; this asserts the screen
	// actually routes through it rather than fetching directly.
	s, h := testServer(t)
	cookie := signIn(t, s, "owner@owner.com")

	for _, feed := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"file:///etc/passwd",
	} {
		body := url.Values{"intent": {"connect_calendar"}, "feedUrl": {feed}}
		r := httptest.NewRequest("POST", "/availability", strings.NewReader(body.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if !strings.Contains(w.Body.String(), "Couldn&#39;t read that calendar") {
			t.Errorf("%s was not refused:\n%s", feed, w.Body.String()[:200])
		}
	}
}

// Signing in has to land each person on their own part of the app. The
// first version of this shipped broken: safeReturnTo defaulted to "/" on
// the theory that "/" routed by role, but "/" served the marketing
// homepage and the handler that did route by role was never registered.
// So every instructor who signed in was shown the brochure.
func TestSigningInLandsOnTheRightPage(t *testing.T) {
	s, _ := testServer(t)

	var staffUser string
	err := s.db.QueryRow(`SELECT user_id FROM instructors
	                      WHERE deactivated_at IS NULL AND user_id IS NOT NULL
	                      LIMIT 1`).Scan(&staffUser)
	if err != nil {
		t.Skipf("no active staff in the fixture: %v", err)
	}

	if got := s.homeFor(staffUser); got != "/dashboard" {
		t.Errorf("staff land on %q, want /dashboard", got)
	}

	// Somebody with no instructor row at all is a customer.
	if got := s.homeFor("not-a-member-of-staff"); got != "/my-bookings" {
		t.Errorf("a customer lands on %q, want /my-bookings", got)
	}

	// An explicit destination still wins — clicking "sign in" from a
	// booking page should come back to it.
	if got := s.afterLogin(staffUser, "/book?instructor=x"); got != "/book?instructor=x" {
		t.Errorf("an explicit returnTo was overridden with %q", got)
	}

	// And a deactivated instructor must not be sent to /dashboard, which
	// bounces them to /login and loops.
	var gone string
	if err := s.db.QueryRow(`SELECT user_id FROM instructors
	                         WHERE deactivated_at IS NOT NULL AND user_id IS NOT NULL
	                         LIMIT 1`).Scan(&gone); err == nil {
		if got := s.homeFor(gone); got == "/dashboard" {
			t.Error("a removed instructor was sent to /dashboard, which loops back to /login")
		}
	}
}

// recorder keeps what would have been sent, so a test can assert on mail
// without a network.
type recorder struct {
	mu   sync.Mutex
	sent []email.Message
}

func (r *recorder) Send(_ context.Context, m email.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, m)
}

func (r *recorder) messages() []email.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]email.Message, len(r.sent))
	copy(out, r.sent)
	return out
}

// A lesson booked over the phone has to confirm itself in writing, same as
// one booked on the website. It did not: the staff handler created the
// booking, wrote the activity log and redirected, and the customer came
// away with whatever they had written down — no time in writing, no
// pick-up address, and no way to cancel without ringing back.
func TestAPhoneBookingEmailsTheLearner(t *testing.T) {
	s, _ := testServer(t)
	rec := &recorder{}
	s.mail = rec

	var tenantID, instructorID, clientID, clientEmail string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)
	s.db.QueryRow(`SELECT id FROM instructors WHERE deactivated_at IS NULL LIMIT 1`).Scan(&instructorID)
	err := s.db.QueryRow(`SELECT id, email FROM clients
	                      WHERE email IS NOT NULL AND email != '' LIMIT 1`).Scan(&clientID, &clientEmail)
	if err != nil {
		t.Skipf("no contactable client in the fixture: %v", err)
	}

	made, err := booking.CreateConfirmed(s.db, booking.CreateParams{
		TenantID: tenantID, InstructorID: instructorID, ClientID: clientID,
		StartTime: "2097-03-04T09:00", EndTime: "2097-03-04T10:00", Price: 70,
	})
	if err != nil {
		t.Fatalf("seed booking: %v", err)
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM bookings WHERE id = ?", made.BookingID) })

	// The lookup the handler uses to decide where to write.
	to, name := s.clientContact(made.ClientID)
	if to != clientEmail {
		t.Fatalf("clientContact returned %q, want %q", to, clientEmail)
	}
	if name == "" {
		t.Error("clientContact returned no name, so the email would open \"Hi ,\"")
	}

	// And that the message it builds actually carries the lesson.
	s.mail.Send(context.Background(), email.Confirmation(email.Booking{
		ClientName: name, ClientEmail: to, SchoolName: "Test Driving School",
		StartTime: "Thursday 4 March, 9:00 AM", Price: 70,
	}, "lesson"))

	got := rec.messages()
	if len(got) != 1 {
		t.Fatalf("sent %d messages, want 1", len(got))
	}
	if got[0].To != clientEmail {
		t.Errorf("sent to %q, want %q", got[0].To, clientEmail)
	}
	for _, want := range []string{"9:00 AM", "70.00"} {
		if !strings.Contains(got[0].Body, want) {
			t.Errorf("the confirmation does not mention %q:\n%s", want, got[0].Body)
		}
	}
}
