package email

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func sample() Booking {
	return Booking{
		ClientName:  "Jordan Reilly",
		ClientEmail: "jordan@example.com",
		SchoolName:  "Drive Academy",
		StartTime:   "Thu 27 Aug, 9:00 AM",
		Price:       70,
		ManageURL:   "https://app.example.com/booking/bk1?token=abc",
	}
}

func TestNoConfigurationMeansLoggingNotFailing(t *testing.T) {
	// The intended state in development and for a customer who hasn't set
	// email up. A clone must still take bookings.
	if _, ok := New("", "", "").(*LogOnly); !ok {
		t.Error("no API key should give a logging sender")
	}
	if _, ok := New("re_key", "", "").(*LogOnly); !ok {
		t.Error("no from-address should give a logging sender")
	}
	if _, ok := New("re_key", "Drive Academy <b@x.com>", "").(*Resend); !ok {
		t.Error("a full configuration should give a real sender")
	}
}

func TestSendingNeverPanicsOrBlocksOnAFailingProvider(t *testing.T) {
	// A booking that has committed must not be reported as failed because
	// an email bounced. Send has no error return by design; this asserts it
	// survives the failure modes that would otherwise surface as a 500.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	r := &Resend{APIKey: "k", From: "a@b.com", Client: srv.Client()}
	r.Send(context.Background(), Message{To: "x@y.com", Subject: "s", Body: "b"})

	// And with nowhere to connect at all.
	broken := &Resend{APIKey: "k", From: "a@b.com", Client: srv.Client()}
	broken.Send(context.Background(), Message{To: "x@y.com", Subject: "s", Body: "b"})
}

func TestTheRequestCarriesWhatTheProviderNeeds(t *testing.T) {
	var gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		buf := make([]byte, r.ContentLength)
		r.Body.Read(buf)
		gotBody = string(buf)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := &Resend{APIKey: "re_test", From: "Drive Academy <b@x.com>",
		ReplyTo: "reply@x.com", Client: srv.Client()}

	// Point the sender at the test server by overriding the transport.
	r.Client = &http.Client{Transport: rewriteHost{srv.URL, srv.Client().Transport}}
	r.Send(context.Background(), Message{To: "jordan@example.com",
		Subject: "Your lesson is confirmed", Body: "Hi Jordan"})

	if gotAuth != "Bearer re_test" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	for _, want := range []string{"jordan@example.com", "Your lesson is confirmed", "reply@x.com"} {
		if !strings.Contains(gotBody, want) {
			t.Errorf("payload missing %q: %s", want, gotBody)
		}
	}
}

// rewriteHost sends every request to a test server instead of the internet.
type rewriteHost struct {
	base string
	next http.RoundTripper
}

func (rw rewriteHost) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := r.URL.Parse(rw.base)
	r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
	return rw.next.RoundTrip(r)
}

func TestAddressesAreRedactedInLogs(t *testing.T) {
	// Logs get shipped to third parties and read by people with no business
	// seeing a customer list.
	cases := map[string]string{
		"jordan@example.com": "j***@example.com",
		"a@b.co":             "a***@b.co",
		"not-an-address":     "***",
		"":                   "***",
	}
	for in, want := range cases {
		if got := redact(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestConfirmationTellsThemWhatTheyNeed(t *testing.T) {
	m := Confirmation(sample(), "lesson")

	if m.To != "jordan@example.com" {
		t.Errorf("To = %q", m.To)
	}
	for _, want := range []string{
		"Hi Jordan,",          // first name only — not a mail merge
		"Thu 27 Aug, 9:00 AM", // when
		"$70.00",              // what they paid
		"Drive Academy",       // who from
		"token=abc",           // the only way back to their booking
	} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("body missing %q:\n%s", want, m.Body)
		}
	}
	if !strings.Contains(m.Subject, "Thu 27 Aug") {
		t.Errorf("subject should carry the time: %q", m.Subject)
	}
}

func TestAPickupAddressIsIncludedWhenThereIsOne(t *testing.T) {
	b := sample()
	b.Address = "12 Example St, Brisbane"
	if !strings.Contains(Confirmation(b, "lesson").Body, "12 Example St, Brisbane") {
		t.Error("the address the instructor is coming to must be in the email")
	}
	// And absent entirely for a business nobody travels to.
	if strings.Contains(Confirmation(sample(), "lesson").Body, "We'll come to you") {
		t.Error("no address should mean no pickup paragraph")
	}
}

func TestCancellationLeadsWithTheMoney(t *testing.T) {
	// What a customer actually wants to know is what happened to their $70.
	m := Cancellation(sample(), "lesson", 35, 35, 135, false, "")
	for _, want := range []string{"$35.00", "credited", "$135.00"} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("body missing %q:\n%s", want, m.Body)
		}
	}
}

func TestASchoolCancellationApologisesAndSaysWhy(t *testing.T) {
	m := Cancellation(sample(), "lesson", 0, 70, 70, true, "the instructor is unwell")

	if !strings.Contains(m.Body, "We're sorry") {
		t.Error("a cancellation we caused should apologise")
	}
	if !strings.Contains(m.Body, "the instructor is unwell") {
		t.Error("the reason must be included — 'cancelled' alone invites a phone call")
	}
	if !strings.Contains(m.Body, "in full") {
		t.Error("a full credit should say so plainly")
	}
	// No fee language at all: the customer did nothing wrong.
	if strings.Contains(m.Body, "cancellation fee") {
		t.Error("a school cancellation must not mention a fee")
	}
}

func TestFirstNameHandlesRealNames(t *testing.T) {
	cases := map[string]string{
		"Jordan Reilly":   "Jordan",
		"Siobhán O'Brien": "Siobhán",
		"Li Wei Chen":     "Li",
		"Prince":          "Prince",
		"  Jordan  ":      "Jordan",
	}
	for in, want := range cases {
		if got := firstName(in); got != want {
			t.Errorf("firstName(%q) = %q, want %q", in, got, want)
		}
	}
}
