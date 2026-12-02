// Package payment talks to Stripe.
//
// Hand-rolled against net/http rather than the official SDK. This app makes
// three calls — create a PaymentIntent, read one back, and verify a webhook
// — and the SDK is a large dependency tree for that. Keeping it out is most
// of why the deployed binary is one small file.
//
// The money rule that matters most lives in the caller, not here: NEVER
// trust a price from the client. The form says which service was chosen;
// the amount is derived server-side. A hidden price input was exploitable.
package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client is a configured Stripe connection. Nil when the deployment has no
// keys, which is a valid state — a clone can take bookings before payments
// are set up.
type Client struct {
	SecretKey     string
	WebhookSecret string
	HTTP          *http.Client
	// BaseURL is overridable so tests never reach the real API.
	BaseURL string
}

func New(secretKey, webhookSecret string) *Client {
	if secretKey == "" {
		return nil
	}
	return &Client{
		SecretKey:     secretKey,
		WebhookSecret: webhookSecret,
		HTTP:          &http.Client{Timeout: 20 * time.Second},
		BaseURL:       "https://api.stripe.com",
	}
}

// Intent is the part of a PaymentIntent this app uses.
type Intent struct {
	ID           string `json:"id"`
	ClientSecret string `json:"client_secret"`
	Status       string `json:"status"`
	Amount       int64  `json:"amount"`
	Currency     string `json:"currency"`
	Metadata     map[string]string
}

// CreateIntent opens a payment.
//
// The amount is in the currency's smallest unit — cents for AUD. Passing
// dollars would undercharge by a hundredfold, so the conversion happens
// here rather than at each call site.
func (c *Client) CreateIntent(ctx context.Context, dollars float64, currency string,
	metadata map[string]string) (Intent, error) {

	form := url.Values{
		"amount":   {strconv.FormatInt(toMinorUnits(dollars), 10)},
		"currency": {strings.ToLower(currency)},
		// Let Stripe offer whatever the account has enabled — card, Apple
		// Pay, Google Pay — rather than naming them here. Wallets then need
		// no new payment code, only domain registration.
		"automatic_payment_methods[enabled]": {"true"},
	}
	for k, v := range metadata {
		form.Set("metadata["+k+"]", v)
	}

	var intent Intent
	err := c.post(ctx, "/v1/payment_intents", form, &intent)
	return intent, err
}

// GetIntent reads a payment back.
//
// Used when fulfilling: the webhook says an intent succeeded, and this
// confirms it rather than trusting the body of a request from the internet.
func (c *Client) GetIntent(ctx context.Context, id string) (Intent, error) {
	var intent Intent
	err := c.get(ctx, "/v1/payment_intents/"+url.PathEscape(id), &intent)
	return intent, err
}

// toMinorUnits converts dollars to cents, rounding rather than truncating.
//
// Truncation loses a cent on anything like 70.005 and, worse, int64(x*100)
// on a float that is really 6999.999999 silently charges $69.99.
func toMinorUnits(dollars float64) int64 {
	if dollars < 0 {
		return 0
	}
	return int64(dollars*100 + 0.5)
}

func (c *Client) post(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+path,
		strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req, out)
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
	req.SetBasicAuth(c.SecretKey, "")

	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("stripe request failed: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 {
		// Stripe's message is useful to a developer reading logs, but it is
		// never shown to a customer — it can name internal details.
		var e struct {
			Error struct {
				Message string `json:"message"`
				Type    string `json:"type"`
			} `json:"error"`
		}
		json.NewDecoder(res.Body).Decode(&e)
		return fmt.Errorf("stripe %d: %s (%s)", res.StatusCode, e.Error.Message, e.Error.Type)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

/* ---------------------------------------------------------- webhooks */

// Tolerance bounds how old a webhook may be.
//
// Without it a captured request can be replayed forever, and this endpoint
// moves money. Five minutes matches Stripe's own recommendation and leaves
// room for clock skew between their servers and ours.
const Tolerance = 5 * time.Minute

var (
	ErrNoSignature      = errors.New("no stripe signature header")
	ErrSignatureInvalid = errors.New("stripe signature does not match")
	ErrTooOld           = errors.New("stripe signature is outside the tolerance window")
)

// Event is a verified webhook.
type Event struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object json.RawMessage `json:"object"`
	} `json:"data"`
}

// VerifyWebhook checks a payload against the Stripe-Signature header and
// returns the event.
//
// This is the only thing standing between the internet and "mark this
// booking paid". The signature is computed over "<timestamp>.<raw body>",
// so the body must be the exact bytes received — re-encoding the JSON first
// changes it and every signature fails.
func (c *Client) VerifyWebhook(payload []byte, header string, now time.Time) (Event, error) {
	var e Event

	if header == "" {
		return e, ErrNoSignature
	}

	var timestamp string
	var signatures []string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			timestamp = v
		case "v1":
			// There can be several during a secret rotation, and any one
			// matching is enough.
			signatures = append(signatures, v)
		}
	}
	if timestamp == "" || len(signatures) == 0 {
		return e, ErrNoSignature
	}

	sent, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return e, ErrNoSignature
	}
	if age := now.Sub(time.Unix(sent, 0)); age > Tolerance || age < -Tolerance {
		return e, ErrTooOld
	}

	mac := hmac.New(sha256.New, []byte(c.WebhookSecret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(payload)
	expected := hex.EncodeToString(mac.Sum(nil))

	matched := false
	for _, s := range signatures {
		// Constant time, and every candidate is checked rather than
		// breaking early, so the comparison leaks nothing by timing.
		if hmac.Equal([]byte(s), []byte(expected)) {
			matched = true
		}
	}
	if !matched {
		return e, ErrSignatureInvalid
	}

	if err := json.Unmarshal(payload, &e); err != nil {
		return e, fmt.Errorf("webhook body is not an event: %w", err)
	}
	return e, nil
}

// IntentFrom pulls the PaymentIntent out of a verified event.
func IntentFrom(e Event) (Intent, error) {
	var raw struct {
		ID       string            `json:"id"`
		Status   string            `json:"status"`
		Amount   int64             `json:"amount"`
		Currency string            `json:"currency"`
		Metadata map[string]string `json:"metadata"`
	}
	if err := json.Unmarshal(e.Data.Object, &raw); err != nil {
		return Intent{}, err
	}
	return Intent{
		ID: raw.ID, Status: raw.Status, Amount: raw.Amount,
		Currency: raw.Currency, Metadata: raw.Metadata,
	}, nil
}

// Refund is money returned to the card.
type Refund struct {
	ID     string `json:"id"`
	Amount int64  `json:"amount"`
	Status string `json:"status"`
}

// CreateRefund returns money against a payment intent.
//
// Partial by amount, because a cancellation fee may be retained: a $70
// lesson cancelled inside the window might refund $63 and keep $7. Stripe
// rejects a refund larger than the charge, and so does the caller before
// getting here — but the amount is sent explicitly rather than left to
// default to the whole charge, because "refund everything" should be a
// decision somebody made, not what happens when a field is missing.
func (c *Client) CreateRefund(ctx context.Context, intentID string, dollars float64) (Refund, error) {
	form := url.Values{
		"payment_intent": {intentID},
		"amount":         {strconv.FormatInt(toMinorUnits(dollars), 10)},
	}
	var out Refund
	err := c.post(ctx, "/v1/refunds", form, &out)
	return out, err
}
