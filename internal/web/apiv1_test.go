package web

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/booking"
)

// The phone app's API. These are the same properties the HTML handlers are
// tested for — an instructor cannot reach a colleague's booking, the
// learner list is the owner's, the password form is throttled — asserted
// through the other door, because a second transport over the same data is
// a second chance to forget one.

// appToken mints a bearer token for an address, the way signing in would.
func appToken(t *testing.T, s *Server, email string) string {
	t.Helper()
	var userID string
	if err := s.db.QueryRow("SELECT id FROM user WHERE email = ?", email).Scan(&userID); err != nil {
		t.Skipf("no user %s: %v", email, err)
	}
	token, _, err := s.sessions.CreateToken(userID)
	if err != nil {
		t.Fatalf("minting a token: %v", err)
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM session WHERE token = ?", token) })
	return token
}

// call sends a request as whoever the token belongs to. An empty token
// sends no Authorization header at all, which is the signed-out case.
func call(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// seedLesson puts one confirmed lesson in the diary of the named
// instructor, far enough in the future that no cancellation fee applies.
func seedLesson(t *testing.T, s *Server, instructorID, start string) string {
	t.Helper()
	var tenantID string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)

	made, err := booking.CreateConfirmed(s.db, booking.CreateParams{
		TenantID: tenantID, InstructorID: instructorID, ClientID: "c_one",
		StartTime: start, EndTime: start[:11] + "10:00", Price: 70,
	})
	if err != nil {
		t.Skipf("seeding a booking: %v", err)
	}
	t.Cleanup(func() { s.db.Exec("DELETE FROM bookings WHERE id = ?", made.BookingID) })
	return made.BookingID
}

func TestSigningInToTheAppReturnsAWorkingToken(t *testing.T) {
	_, h := testServer(t)

	w := call(h, "POST", "/api/v1/session", "",
		`{"email":"owner@owner.com","password":"123"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("sign in returned %d: %s", w.Code, w.Body.String())
	}

	var out appSessionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("the response is not the documented shape: %v", err)
	}
	if out.Token == "" {
		t.Fatal("no token, so the app has nothing to store")
	}
	if out.ExpiresAt == "" {
		t.Error("no expiry, so the app cannot tell a stale token from a revoked one")
	}
	if !out.User.IsOwner || out.User.Role != "owner" {
		t.Errorf("the owner came back as %+v", out.User)
	}

	// And the token actually opens a door.
	me := call(h, "GET", "/api/v1/me", out.Token, "")
	if me.Code != http.StatusOK {
		t.Fatalf("/me with a fresh token returned %d", me.Code)
	}
	if !strings.Contains(me.Body.String(), "owner@owner.com") {
		t.Errorf("/me did not describe the signed-in user: %s", me.Body.String())
	}

	// Signing out revokes it, rather than leaving it live until it
	// expires — a phone left in a cab has to stop working now.
	if out := call(h, "DELETE", "/api/v1/session", out.Token, ""); out.Code != http.StatusOK {
		t.Fatalf("sign out returned %d", out.Code)
	}
	if after := call(h, "GET", "/api/v1/me", out.Token, ""); after.Code != http.StatusUnauthorized {
		t.Fatalf("a revoked token still answered %d, want 401", after.Code)
	}
}

func TestTheAppRefusesEveryoneWhoIsNotStaff(t *testing.T) {
	// Three different people, all of whom must be turned away: nobody at
	// all, a learner with a perfectly valid session, and an instructor who
	// has been removed from the team. The last one matters most — their
	// password still authenticates, so the boundary has to be the app.
	s, h := testServer(t)
	paths := []string{"/api/v1/me", "/api/v1/today", "/api/v1/bookings"}

	for _, path := range paths {
		if w := call(h, "GET", path, "", ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s with no token returned %d, want 401", path, w.Code)
		}
		if w := call(h, "GET", path, "not-a-real-token", ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s with a made-up token returned %d, want 401", path, w.Code)
		}
	}

	learner := appToken(t, s, "user1@user1.com")
	removed := appToken(t, s, "gone@gone.com")
	for _, path := range paths {
		if w := call(h, "GET", path, learner, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s as a learner returned %d, want 401", path, w.Code)
		}
		if w := call(h, "GET", path, removed, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s as a removed instructor returned %d, want 401", path, w.Code)
		}
	}
}

func TestTheAppWillNotSignInALearner(t *testing.T) {
	// Refused at the door rather than let into a shell that fails on every
	// screen. It admits nothing: they authenticated, so they already knew
	// the account was theirs.
	s, h := testServer(t)
	s.loginLimiter = newLimiter(100, 0) // not what this test is about

	var hash string
	err := s.db.QueryRow(`SELECT a.password FROM account a JOIN user u ON u.id = a.user_id
	                      WHERE u.email = 'owner@owner.com'`).Scan(&hash)
	if err != nil {
		t.Skipf("no credential in the fixture: %v", err)
	}
	// Give the learner the owner's known-good hash, so the password is
	// right and the only thing refusing them is that they are not staff.
	s.db.Exec(`INSERT INTO account (id, account_id, provider_id, user_id, password,
	           created_at, updated_at)
	           VALUES ('a_learner_test', 'user1@user1.com', 'credential', 'u_user1', ?,
	                   '2024-01-01T09:00', '2024-01-01T09:00')`, hash)
	t.Cleanup(func() { s.db.Exec("DELETE FROM account WHERE id = 'a_learner_test'") })

	w := call(h, "POST", "/api/v1/session", "",
		`{"email":"user1@user1.com","password":"123"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("a learner signing in got %d, want 403: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "token") {
		t.Error("a learner was given a token")
	}
}

func TestTheAppSignInIsThrottledLikeTheWebForm(t *testing.T) {
	// Otherwise the app is the way around the limit the form has: the same
	// address, the same limiter, whichever door the guesses come through.
	_, h := testServer(t)

	var last *httptest.ResponseRecorder
	for i := 0; i < 8; i++ {
		last = call(h, "POST", "/api/v1/session", "",
			`{"email":"throttle-app@test.invalid","password":"x"}`)
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("eight attempts in a row ended with %d, want 429", last.Code)
	}
	if !strings.Contains(last.Body.String(), "Too many attempts") {
		t.Errorf("the refusal does not say why: %s", last.Body.String())
	}
}

func TestAWrongPasswordAndAnUnknownAddressReadTheSame(t *testing.T) {
	// Saying which would turn the endpoint into a way to discover who has
	// an account.
	s, h := testServer(t)
	s.loginLimiter = newLimiter(100, 0)

	wrong := call(h, "POST", "/api/v1/session", "",
		`{"email":"owner@owner.com","password":"nope"}`)
	unknown := call(h, "POST", "/api/v1/session", "",
		`{"email":"nobody@nowhere.invalid","password":"nope"}`)

	if wrong.Code != http.StatusUnauthorized || unknown.Code != http.StatusUnauthorized {
		t.Fatalf("statuses %d and %d, want 401 for both", wrong.Code, unknown.Code)
	}
	if wrong.Body.String() != unknown.Body.String() {
		t.Fatalf("the two cases differ:\n%s\n%s", wrong.Body.String(), unknown.Body.String())
	}
}

func TestAnInstructorCannotActOnAColleaguesBookingThroughTheApp(t *testing.T) {
	// The bug this guard exists for: the listing scoped an instructor to
	// their own bookings, but the action only checked the tenant, so a
	// posted id cancelled a colleague's booking — or marked it a no-show
	// and charged that customer a fee. A second transport is a second
	// chance to make it again, which is why applyBookingAction is shared.
	s, h := testServer(t)

	id := seedLesson(t, s, "i_two", "2098-06-02T09:00")
	token := appToken(t, s, "inst1@inst1.com")

	w := call(h, "POST", "/api/v1/bookings/"+id+"/action", token,
		`{"intent":"cancel_school"}`)
	if w.Code == http.StatusOK {
		t.Fatal("an instructor cancelled a colleague's booking")
	}
	// "Not found", never "forbidden": the response must not confirm which
	// ids are real.
	if !strings.Contains(strings.ToLower(w.Body.String()), "not found") {
		t.Errorf("the refusal reveals more than it should: %s", w.Body.String())
	}

	var status string
	s.db.QueryRow("SELECT status FROM bookings WHERE id = ?", id).Scan(&status)
	if status != "confirmed" {
		t.Fatalf("the booking is now %q — the action went through", status)
	}

	// Reading it is refused the same way, so the detail screen cannot be
	// used to browse the school's diary either.
	if r := call(h, "GET", "/api/v1/bookings/"+id, token, ""); r.Code != http.StatusNotFound {
		t.Errorf("reading a colleague's booking returned %d, want 404", r.Code)
	}

	// And the instructor it belongs to is still allowed through.
	own := appToken(t, s, "inst2@inst2.com")
	if r := call(h, "GET", "/api/v1/bookings/"+id, own, ""); r.Code != http.StatusOK {
		t.Fatalf("the booking's own instructor was refused with %d", r.Code)
	}
	if w := call(h, "POST", "/api/v1/bookings/"+id+"/action", own,
		`{"intent":"complete"}`); w.Code != http.StatusOK {
		t.Fatalf("the booking's own instructor could not complete it: %d %s", w.Code, w.Body.String())
	}
}

func TestAnUnknownActionIsTheCallersMistakeAndARefusalIsAConflict(t *testing.T) {
	// Two different failures, and the app shows them differently: one is a
	// bug in the client, the other is a sentence the staff member should
	// read.
	s, h := testServer(t)
	id := seedLesson(t, s, "i_one", "2098-06-03T09:00")
	token := appToken(t, s, "inst1@inst1.com")

	if w := call(h, "POST", "/api/v1/bookings/"+id+"/action", token,
		`{"intent":"set_fire_to"}`); w.Code != http.StatusBadRequest {
		t.Errorf("an unknown intent returned %d, want 400", w.Code)
	}

	// Completing twice: the second is refused because the booking is no
	// longer confirmed.
	call(h, "POST", "/api/v1/bookings/"+id+"/action", token, `{"intent":"complete"}`)
	w := call(h, "POST", "/api/v1/bookings/"+id+"/action", token, `{"intent":"complete"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("completing an already-completed booking returned %d, want 409", w.Code)
	}
	if !strings.Contains(w.Body.String(), "confirmed") {
		t.Errorf("the conflict does not explain itself: %s", w.Body.String())
	}
}

func TestTheLearnerListIsTheOwnersAndAnswers404ToAnInstructor(t *testing.T) {
	// It carries contact details and spending for people an individual
	// instructor never teaches. 404 rather than 403 — they have no
	// business knowing the endpoint is there.
	s, h := testServer(t)

	instructor := appToken(t, s, "inst1@inst1.com")
	for _, path := range []string{"/api/v1/clients", "/api/v1/clients/c_one"} {
		w := call(h, "GET", path, instructor, "")
		if w.Code != http.StatusNotFound {
			t.Errorf("%s as an instructor returned %d, want 404", path, w.Code)
		}
		if strings.Contains(w.Body.String(), "@") {
			t.Errorf("%s leaked a contact detail to an instructor: %s", path, w.Body.String())
		}
	}

	owner := appToken(t, s, "owner@owner.com")
	if w := call(h, "GET", "/api/v1/clients", owner, ""); w.Code != http.StatusOK {
		t.Fatalf("the owner got %d for the learner list", w.Code)
	}
	w := call(h, "GET", "/api/v1/clients/c_one", owner, "")
	if w.Code != http.StatusOK {
		t.Fatalf("the owner got %d for one learner", w.Code)
	}
	var detail appClientDetail
	if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatalf("the detail is not the documented shape: %v", err)
	}
	if detail.Name == "" {
		t.Error("the learner came back without a name")
	}
	// A learner id from nowhere must not resolve to whatever is first.
	if w := call(h, "GET", "/api/v1/clients/not-a-learner", owner, ""); w.Code != http.StatusNotFound {
		t.Errorf("an invented learner id returned %d, want 404", w.Code)
	}
}

func TestAnInstructorSeesOnlyTheirOwnDiary(t *testing.T) {
	// The same scoping the web list has. An owner sees the school.
	s, h := testServer(t)

	seedLesson(t, s, "i_two", "2098-06-04T09:00")

	read := func(token string) []appBooking {
		w := call(h, "GET", "/api/v1/bookings?scope=upcoming", token, "")
		if w.Code != http.StatusOK {
			t.Fatalf("the bookings list returned %d: %s", w.Code, w.Body.String())
		}
		var out struct {
			Bookings []appBooking `json:"bookings"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("not the documented shape: %v", err)
		}
		return out.Bookings
	}

	for _, b := range read(appToken(t, s, "inst1@inst1.com")) {
		if b.InstructorName == "Ingrid Second" {
			t.Fatalf("an instructor was shown a colleague's lesson: %+v", b)
		}
		if !b.Mine {
			t.Errorf("an instructor was shown a lesson they may not act on: %+v", b)
		}
	}

	var sawColleague bool
	for _, b := range read(appToken(t, s, "owner@owner.com")) {
		if b.InstructorName == "Ingrid Second" {
			sawColleague = true
		}
	}
	if !sawColleague {
		t.Error("the owner cannot see the whole school's diary")
	}
}

func TestUpcomingAndPastAreDecidedOnTheServer(t *testing.T) {
	// The stored times carry no timezone, so a phone that split them itself
	// would be hours out — and in the wrong direction half the year. The
	// server knows the school's zone; it answers.
	s, h := testServer(t)
	token := appToken(t, s, "owner@owner.com")

	seedLesson(t, s, "i_one", "2098-06-05T09:00")
	seedLesson(t, s, "i_one", "2019-06-05T09:00")

	read := func(scope string) []appBooking {
		w := call(h, "GET", "/api/v1/bookings?scope="+scope, token, "")
		var out struct {
			Bookings []appBooking `json:"bookings"`
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.Bookings
	}

	upcoming, past := read("upcoming"), read("past")
	if len(upcoming) == 0 || len(past) == 0 {
		t.Fatalf("got %d upcoming and %d past, want both", len(upcoming), len(past))
	}
	for _, b := range upcoming {
		if b.Past {
			t.Errorf("a past lesson is in the upcoming list: %+v", b)
		}
	}
	for _, b := range past {
		if !b.Past {
			t.Errorf("an upcoming lesson is in the past list: %+v", b)
		}
	}
	// Upcoming reads forwards: the next lesson belongs at the top.
	for i := 1; i < len(upcoming); i++ {
		if upcoming[i].StartTime < upcoming[i-1].StartTime {
			t.Fatalf("the upcoming list is not in time order: %s before %s",
				upcoming[i-1].StartTime, upcoming[i].StartTime)
		}
	}

	if w := call(h, "GET", "/api/v1/bookings?scope=sideways", token, ""); w.Code != http.StatusBadRequest {
		t.Errorf("an unknown scope returned %d, want 400", w.Code)
	}
}

func TestTodayCarriesItsOwnLabelsAndCounters(t *testing.T) {
	// The app renders what it is given. A naive string parsed on the phone
	// is the timezone bug this project keeps paying for, so the formatting
	// happens where the school's zone is known.
	s, h := testServer(t)
	w := call(h, "GET", "/api/v1/today", appToken(t, s, "owner@owner.com"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("today returned %d: %s", w.Code, w.Body.String())
	}

	var out appTodayResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("not the documented shape: %v", err)
	}
	if len(out.Date) != 10 {
		t.Errorf("date is %q, want a bare YYYY-MM-DD", out.Date)
	}
	if out.DateLabel == "" || out.DateLabel == out.Date {
		t.Errorf("dateLabel is %q — the app would have to format it itself", out.DateLabel)
	}
	if len(out.Stats) == 0 {
		t.Error("no counters, so the screen has nothing above the list")
	}
	// An empty day is a real state, not a failure: the field has to be an
	// array either way or the client's decoder breaks on a quiet Sunday.
	if !strings.Contains(w.Body.String(), `"bookings":[`) {
		t.Errorf("bookings is not an array: %s", w.Body.String())
	}
}

func TestUsingTheAppPushesItsTokenExpiryOut(t *testing.T) {
	// An app that logs you out while you are standing beside a car with a
	// learner waiting is a broken tool.
	s, h := testServer(t)
	token := appToken(t, s, "owner@owner.com")

	var before int64
	s.db.QueryRow("SELECT expires_at FROM session WHERE token = ?", token).Scan(&before)
	// Wind the clock on, so the refreshed expiry is measurably later rather
	// than the same millisecond.
	s.db.Exec("UPDATE session SET expires_at = ? WHERE token = ?", before-60_000, token)

	if w := call(h, "GET", "/api/v1/me", token, ""); w.Code != http.StatusOK {
		t.Fatalf("/me returned %d", w.Code)
	}

	var after int64
	s.db.QueryRow("SELECT expires_at FROM session WHERE token = ?", token).Scan(&after)
	if after <= before-60_000 {
		t.Fatalf("the expiry did not move: %d then %d", before-60_000, after)
	}
}

func TestTheOwnerCannotDeleteTheirAccountFromTheApp(t *testing.T) {
	// The owner's account is the school's. Deleting it from a phone would
	// leave a school nobody can run.
	s, h := testServer(t)
	token := appToken(t, s, "owner@owner.com")

	if w := call(h, "DELETE", "/api/v1/account", token, ""); w.Code != http.StatusConflict {
		t.Fatalf("deleting the owner returned %d, want 409: %s", w.Code, w.Body.String())
	}
	if w := call(h, "GET", "/api/v1/me", token, ""); w.Code != http.StatusOK {
		t.Fatalf("the owner was signed out by a refused delete: %d", w.Code)
	}
}

func TestAnInstructorCanDeleteTheirOwnAccount(t *testing.T) {
	s, h := testServer(t)

	var instructorID, userID string
	if err := s.db.QueryRow(`SELECT id, user_id FROM instructors WHERE email = ?`,
		"inst1@inst1.com").Scan(&instructorID, &userID); err != nil {
		t.Skipf("no inst1: %v", err)
	}
	lesson := seedLesson(t, s, instructorID, "2098-06-03T09:00")
	token := appToken(t, s, "inst1@inst1.com")

	if w := call(h, "DELETE", "/api/v1/account", token, ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete returned %d: %s", w.Code, w.Body.String())
	}

	// Signed out everywhere, and the password no longer works.
	if w := call(h, "GET", "/api/v1/me", token, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("the token still works after deleting the account: %d", w.Code)
	}
	if w := call(h, "POST", "/api/v1/session", "",
		`{"email":"inst1@inst1.com","password":"123"}`); w.Code == http.StatusOK {
		t.Error("the old address and password still sign in")
	}

	var deactivated sql.NullString
	var staffEmail, userEmail string
	s.db.QueryRow(`SELECT deactivated_at, email FROM instructors WHERE id = ?`, instructorID).
		Scan(&deactivated, &staffEmail)
	s.db.QueryRow(`SELECT email FROM user WHERE id = ?`, userID).Scan(&userEmail)
	if !deactivated.Valid {
		t.Error("the instructor is still on the team")
	}
	if strings.Contains(staffEmail, "inst1") || strings.Contains(userEmail, "inst1") {
		t.Errorf("the email address was kept: %q / %q", staffEmail, userEmail)
	}
	var credentials int
	s.db.QueryRow(`SELECT COUNT(*) FROM account WHERE user_id = ?`, userID).Scan(&credentials)
	if credentials != 0 {
		t.Error("the password row was kept")
	}

	// The school's record of the lesson is not theirs to delete.
	var still int
	s.db.QueryRow(`SELECT COUNT(*) FROM bookings WHERE id = ?`, lesson).Scan(&still)
	if still != 1 {
		t.Error("deleting an account deleted a booking")
	}

	var logged int
	s.db.QueryRow(`SELECT COUNT(*) FROM activity_log WHERE action = 'staff.account_deleted'`).Scan(&logged)
	if logged != 1 {
		t.Error("the owner is not told somebody deleted their account")
	}
}
