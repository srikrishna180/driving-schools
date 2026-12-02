package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const webhookSecret = "whsec_test"

func client() *Client {
	c := New("sk_test_x", webhookSecret)
	c.BaseURL = ""
	return c
}

// sign produces a header the way Stripe does.
func sign(payload string, at time.Time, secret string) string {
	ts := fmt.Sprintf("%d", at.Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + payload))
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestNoSecretKeyMeansNoClient(t *testing.T) {
	// A clone can take bookings before payments are set up.
	if New("", "whsec") != nil {
		t.Error("an empty secret key should give no client")
	}
	if New("sk_test", "") == nil {
		t.Error("a secret key should give a client even with no webhook secret")
	}
}

func TestDollarsBecomeCentsWithoutLosingOne(t *testing.T) {
	// Passing dollars where Stripe wants cents undercharges a hundredfold;
	// truncating instead of rounding loses a cent on prices that float
	// arithmetic cannot represent exactly.
	cases := map[float64]int64{
		70:     7000,
		105.50: 10550,
		0.01:   1,
		0:      0,
		69.99:  6999,
		130.45: 13045,
		// 8.115 is 8.114999... in binary; truncation would give 811.
		8.12: 812,
	}
	for dollars, want := range cases {
		if got := toMinorUnits(dollars); got != want {
			t.Errorf("toMinorUnits(%v) = %d, want %d", dollars, got, want)
		}
	}
	if got := toMinorUnits(-5); got != 0 {
		t.Errorf("a negative amount gave %d, want 0", got)
	}
}

func TestCreateIntentSendsWhatStripeNeeds(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, r.ContentLength)
		r.Body.Read(buf)
		got = string(buf)

		user, _, _ := r.BasicAuth()
		if user != "sk_test_x" {
			t.Errorf("auth user = %q, want the secret key", user)
		}
		w.Write([]byte(`{"id":"pi_1","client_secret":"pi_1_secret","status":"requires_payment_method"}`))
	}))
	defer srv.Close()

	c := New("sk_test_x", webhookSecret)
	c.BaseURL = srv.URL

	intent, err := c.CreateIntent(context.Background(), 70, "AUD",
		map[string]string{"bookingId": "bk1", "guestEmail": "a@b.com"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if intent.ID != "pi_1" || intent.ClientSecret != "pi_1_secret" {
		t.Fatalf("intent = %+v", intent)
	}

	for _, want := range []string{
		"amount=7000",               // cents, not dollars
		"currency=aud",              // Stripe wants it lowercase
		"automatic_payment_methods", // so wallets need no new payment code
		"metadata%5BbookingId%5D=bk1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("request missing %q:\n%s", want, got)
		}
	}
}

func TestStripeErrorsDoNotLeakToCustomers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"No such customer: cus_internal","type":"invalid_request_error"}}`))
	}))
	defer srv.Close()

	c := New("sk_test_x", webhookSecret)
	c.BaseURL = srv.URL

	_, err := c.CreateIntent(context.Background(), 70, "AUD", nil)
	if err == nil {
		t.Fatal("a 400 should be an error")
	}
	// The detail belongs in logs for a developer, never on a customer's
	// screen — which is why callers render their own message.
	if !strings.Contains(err.Error(), "invalid_request_error") {
		t.Errorf("the error should carry Stripe's type for logs: %v", err)
	}
}

func TestAValidWebhookIsAccepted(t *testing.T) {
	payload := `{"id":"evt_1","type":"payment_intent.succeeded","data":{"object":{"id":"pi_1","status":"succeeded","amount":7000,"currency":"aud","metadata":{"bookingId":"bk1"}}}}`
	now := time.Now()

	e, err := client().VerifyWebhook([]byte(payload), sign(payload, now, webhookSecret), now)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if e.Type != "payment_intent.succeeded" {
		t.Fatalf("type = %q", e.Type)
	}

	intent, err := IntentFrom(e)
	if err != nil {
		t.Fatalf("intent: %v", err)
	}
	if intent.ID != "pi_1" || intent.Amount != 7000 {
		t.Fatalf("intent = %+v", intent)
	}
	if intent.Metadata["bookingId"] != "bk1" {
		t.Error("metadata is how fulfilment finds the booking")
	}
}

func TestAnUnsignedOrForgedWebhookIsRefused(t *testing.T) {
	// This endpoint moves money. It is the only thing between the internet
	// and "mark this booking paid".
	payload := `{"id":"evt_1","type":"payment_intent.succeeded"}`
	now := time.Now()
	c := client()

	cases := map[string]string{
		"no header":       "",
		"no signature":    "t=123",
		"no timestamp":    "v1=abc",
		"garbage":         "nonsense",
		"wrong signature": "t=" + fmt.Sprint(now.Unix()) + ",v1=" + strings.Repeat("a", 64),
		"other secret":    sign(payload, now, "whsec_someone_else"),
	}
	for name, header := range cases {
		if _, err := c.VerifyWebhook([]byte(payload), header, now); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestATamperedBodyIsRefused(t *testing.T) {
	// The attack this stops: take a real webhook, change the amount, replay.
	original := `{"id":"evt_1","data":{"object":{"amount":100}}}`
	tampered := `{"id":"evt_1","data":{"object":{"amount":999999}}}`
	now := time.Now()

	header := sign(original, now, webhookSecret)
	if _, err := client().VerifyWebhook([]byte(tampered), header, now); !errors.Is(err, ErrSignatureInvalid) {
		t.Fatalf("a tampered body gave %v, want ErrSignatureInvalid", err)
	}
}

func TestAnOldWebhookIsRefused(t *testing.T) {
	// Without a tolerance window a captured request replays forever.
	payload := `{"id":"evt_1"}`
	now := time.Now()
	old := now.Add(-10 * time.Minute)

	if _, err := client().VerifyWebhook([]byte(payload), sign(payload, old, webhookSecret), now); !errors.Is(err, ErrTooOld) {
		t.Fatalf("a 10-minute-old webhook gave %v, want ErrTooOld", err)
	}

	// Just inside the window must still work, since clocks drift.
	recent := now.Add(-4 * time.Minute)
	if _, err := client().VerifyWebhook([]byte(payload), sign(payload, recent, webhookSecret), now); err != nil {
		t.Fatalf("a 4-minute-old webhook was refused: %v", err)
	}
}

func TestAFutureDatedWebhookIsAlsoRefused(t *testing.T) {
	// Clock skew cuts both ways, but a wildly future timestamp is a forged
	// one trying to stay valid indefinitely.
	payload := `{"id":"evt_1"}`
	now := time.Now()
	future := now.Add(30 * time.Minute)

	if _, err := client().VerifyWebhook([]byte(payload), sign(payload, future, webhookSecret), now); !errors.Is(err, ErrTooOld) {
		t.Fatalf("a future-dated webhook gave %v, want ErrTooOld", err)
	}
}

func TestSeveralSignaturesAreAcceptedDuringRotation(t *testing.T) {
	// Stripe sends more than one v1 while a webhook secret is being
	// rotated; any match is enough, or a rotation drops live payments.
	payload := `{"id":"evt_1"}`
	now := time.Now()

	valid := sign(payload, now, webhookSecret)
	ts, realSig, _ := strings.Cut(valid, ",v1=")
	header := ts + ",v1=" + strings.Repeat("b", 64) + ",v1=" + realSig

	if _, err := client().VerifyWebhook([]byte(payload), header, now); err != nil {
		t.Fatalf("a rotating pair was refused: %v", err)
	}
}
