package directory

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testDir(t *testing.T, body string) *Directory {
	t.Helper()
	path := filepath.Join(t.TempDir(), "schools.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := Open(path)
	if err != nil {
		t.Fatalf("opening the directory: %v", err)
	}
	return d
}

const twoSchools = `{"schools":[
  {"name":"Drive Academy","url":"https://www.driveacademy.au","domains":["driveacademy.au"],
   "addresses":["pat.driveacademy@gmail.com"]},
  {"name":"Southside Driving","url":"https://southside.example","domains":["southside.example"]}
]}`

func post(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/v1/school", strings.NewReader(body))
	req.RemoteAddr = "203.0.113.5:4000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func server(d *Directory) *Server {
	return NewServer(d, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestAnAddressFindsItsSchool(t *testing.T) {
	h := server(testDir(t, twoSchools)).Handler()

	rec := post(h, `{"email":"inst@driveacademy.au"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body)
	}
	var got lookupResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "Drive Academy" || got.URL != "https://www.driveacademy.au" {
		t.Fatalf("wrong school: %+v", got)
	}
}

func TestTheAddressIsMatchedWhateverTheCaseAndSpacing(t *testing.T) {
	h := server(testDir(t, twoSchools)).Handler()

	rec := post(h, `{"email":"  INST@DriveAcademy.AU "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body)
	}
}

// Most small schools are a Gmail address and a car, so matching on the
// domain alone would point every Gmail user in the country at whichever
// school was listed first.
func TestAGmailInstructorIsMatchedByTheirExactAddress(t *testing.T) {
	h := server(testDir(t, twoSchools)).Handler()

	if rec := post(h, `{"email":"pat.driveacademy@gmail.com"}`); rec.Code != http.StatusOK {
		t.Fatalf("the listed address should resolve, got %d", rec.Code)
	}
	if rec := post(h, `{"email":"someone.else@gmail.com"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("an unlisted gmail address must not resolve, got %d", rec.Code)
	}
}

// Someone else's domain and a plausible-looking address have to read the
// same, or this endpoint becomes a way to ask whether a given person is a
// customer of ours.
func TestAnUnknownAddressAndAnUnknownDomainReadTheSame(t *testing.T) {
	h := server(testDir(t, twoSchools)).Handler()

	a := post(h, `{"email":"nobody@driveacademy.au.example"}`)
	b := post(h, `{"email":"definitely-not-staff@southside.example.net"}`)
	if a.Code != http.StatusNotFound || b.Code != http.StatusNotFound {
		t.Fatalf("want both 404, got %d and %d", a.Code, b.Code)
	}
	if a.Body.String() != b.Body.String() {
		t.Fatalf("the two answers differ:\n%s\n%s", a.Body, b.Body)
	}
}

func TestTheLookupIsThrottledPerCaller(t *testing.T) {
	s := server(testDir(t, twoSchools))
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	h := s.Handler()

	for i := 0; i < 30; i++ {
		if rec := post(h, `{"email":"inst@driveacademy.au"}`); rec.Code != http.StatusOK {
			t.Fatalf("attempt %d should have been allowed, got %d", i+1, rec.Code)
		}
	}
	if rec := post(h, `{"email":"inst@driveacademy.au"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("the 31st attempt should be refused, got %d", rec.Code)
	}

	now = now.Add(61 * time.Second)
	if rec := post(h, `{"email":"inst@driveacademy.au"}`); rec.Code != http.StatusOK {
		t.Fatalf("a minute later it should be allowed again, got %d", rec.Code)
	}
}

// Caddy is the only thing bound to :443, so without reading the forwarded
// header every caller shares one bucket and the first busy school locks
// everybody else out.
func TestCallersBehindTheProxyAreThrottledSeparately(t *testing.T) {
	s := server(testDir(t, twoSchools))
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	h := s.Handler()

	send := func(ip string) int {
		req := httptest.NewRequest("POST", "/v1/school", strings.NewReader(`{"email":"inst@driveacademy.au"}`))
		req.Header.Set("X-Forwarded-For", ip+", 10.0.0.1")
		req.RemoteAddr = "127.0.0.1:9999"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	for i := 0; i < 30; i++ {
		send("203.0.113.9")
	}
	if code := send("203.0.113.9"); code != http.StatusTooManyRequests {
		t.Fatalf("the noisy caller should be refused, got %d", code)
	}
	if code := send("198.51.100.4"); code != http.StatusOK {
		t.Fatalf("a different caller should be unaffected, got %d", code)
	}
}

// http would hand the sign-in token to anyone on the same network, so a
// school that has not got a certificate does not belong in the file.
func TestASchoolServedOverPlainHTTPIsRefusedAtStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schools.json")
	os.WriteFile(path, []byte(`{"schools":[{"name":"X","url":"http://x.example","domains":["x.example"]}]}`), 0o600)

	if _, err := Open(path); err == nil {
		t.Fatal("a plain http school should have been refused")
	}
}

func TestAddingASchoolNeedsNoRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schools.json")
	os.WriteFile(path, []byte(twoSchools), 0o600)
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	h := server(d).Handler()

	if rec := post(h, `{"email":"new@northside.example"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("not a customer yet, got %d", rec.Code)
	}

	// Size differs as well as mtime, which is what makes this reliable
	// on a filesystem with one-second timestamps.
	os.WriteFile(path, []byte(`{"schools":[
	  {"name":"Northside Driving","url":"https://northside.example","domains":["northside.example"]}
	]}`), 0o600)

	if rec := post(h, `{"email":"new@northside.example"}`); rec.Code != http.StatusOK {
		t.Fatalf("the new school should answer without a restart, got %d", rec.Code)
	}
}

func TestTheRequiredPagesAreServed(t *testing.T) {
	h := server(testDir(t, twoSchools)).Handler()

	for _, path := range []string{"/", "/privacy", "/support"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: want 200, got %d", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Kerbway") {
			t.Fatalf("%s does not mention the product", path)
		}
	}
}

// The health count is the first thing anybody looks at after editing the
// file. It read zero while lookups were working, which looks like the
// edit failed.
func TestTheHealthCountSeesANewFileToo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schools.json")
	os.WriteFile(path, []byte(`{"schools":[]}`), 0o600)
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := d.Count(); n != 0 {
		t.Fatalf("want 0 to start, got %d", n)
	}

	os.WriteFile(path, []byte(twoSchools), 0o600)
	if n := d.Count(); n != 2 {
		t.Fatalf("want 2 after the edit, got %d", n)
	}
}

// The case this whole feature exists for: four instructors, four gmail
// addresses, nothing to match on but the code the owner gave them.
func TestAGmailSchoolIsFoundByItsCode(t *testing.T) {
	d := NewStatic([]School{{
		Name: "Westside Driving", URL: "https://westside.example", Code: "WEST01",
	}})

	for _, typed := range []string{"WEST01", "west01", "west 01", "WEST-01", " west01 "} {
		got, ok := d.LookupCode(typed)
		if !ok || got.Name != "Westside Driving" {
			t.Fatalf("%q found %v %v", typed, got, ok)
		}
	}
}

// A blank code must not match the schools that have none, or everybody
// who leaves the field empty lands at whichever school is first.
func TestABlankCodeMatchesNothing(t *testing.T) {
	d := NewStatic([]School{{Name: "No Code", URL: "https://nocode.example"}})
	if _, ok := d.LookupCode("   "); ok {
		t.Fatal("a blank code matched a school with no code")
	}
}

// Two schools sharing a code means somebody reaches the wrong server,
// which is the one outcome the directory exists to prevent. It has to be
// a startup failure, not a coin toss at sign-in.
func TestTwoSchoolsCannotShareACode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schools.json")
	os.WriteFile(path, []byte(`{"schools":[
		{"name":"One","url":"https://one.example","code":"DRIVE01"},
		{"name":"Two","url":"https://two.example","code":"drive-01"}
	]}`), 0o600)

	if _, err := Open(path); err == nil {
		t.Fatal("want a refusal, got none")
	}
}
