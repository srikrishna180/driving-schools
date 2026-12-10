// Package guest handles bookings made without an account.
//
// Plenty of people buy a service once. Making them pick a password — or hand
// over a Google account — to book a single lesson loses bookings for no
// benefit to anyone. A guest gives a name, an email and a phone number and
// pays by card; `clients.user_id` has always been nullable, so a guest is
// simply a client row with nobody signed in behind it.
package guest

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// SignToken produces the credential in a guest's manage-booking link.
//
// An HMAC over the booking id, so there is no token table to keep and no way
// to reach another booking by editing the id in the URL. Matches the
// TypeScript scheme byte for byte: links already sitting in customers'
// inboxes have to keep working.
func SignToken(secret, bookingID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("guest-booking:" + bookingID))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// TokenValid checks a presented token in constant time. The token is the
// entire credential, so a timing leak here leaks the credential.
func TokenValid(secret, bookingID, token string) bool {
	return hmac.Equal([]byte(token), []byte(SignToken(secret, bookingID)))
}

// URL is the link that goes in a guest's confirmation email.
func URL(appURL, secret, bookingID string) string {
	return fmt.Sprintf("%s/booking/%s?token=%s",
		strings.TrimSuffix(appURL, "/"), bookingID, SignToken(secret, bookingID))
}

// ErrNotFound covers every refusal: a bad token, a missing booking, and a
// booking belonging to a registered customer all answer the same way. The
// difference would be a way to discover which bookings exist.
var ErrNotFound = errors.New("booking not found")

// Booking is what a guest may see about their own appointment.
type Booking struct {
	ID         string
	StartTime  string
	EndTime    string
	Price      float64
	Status     string
	ClientName string
	Address    string
}

// Resolve returns the booking behind a signed link.
//
// It resolves ONLY a booking whose client has nobody signed in behind them.
// Honouring it for someone who has since made an account would be a second,
// weaker way into a real account — one that never expires and sits in an
// old email.
func Resolve(db *store.DB, secret, bookingID, token string) (Booking, error) {
	var b Booking
	if bookingID == "" || token == "" || !TokenValid(secret, bookingID, token) {
		return b, ErrNotFound
	}

	var userID sql.NullString
	err := db.QueryRow(`
		SELECT b.id, b.start_time, b.end_time, b.price, b.status,
		       c.name, coalesce(b.service_address, ''), c.user_id
		FROM bookings b JOIN clients c ON c.id = b.client_id
		WHERE b.id = ?`, bookingID,
	).Scan(&b.ID, &b.StartTime, &b.EndTime, &b.Price, &b.Status,
		&b.ClientName, &b.Address, &userID)

	if errors.Is(err, sql.ErrNoRows) {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if userID.Valid && userID.String != "" {
		return Booking{}, ErrNotFound
	}
	return b, nil
}

// Details are what a guest gives at checkout.
type Details struct {
	Name    string
	Email   string
	Phone   string
	Address string
}

// ErrDetails is a validation refusal the person should read.
type ErrDetails struct{ Message string }

func (e *ErrDetails) Error() string { return e.Message }

var emailish = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// ParseDetails validates lightly: enough to catch a typo, not to police
// addresses. Over-strict validation here rejects real customers.
func ParseDetails(name, email, phone, address string) (Details, error) {
	d := Details{
		Name:    strings.TrimSpace(name),
		Email:   strings.ToLower(strings.TrimSpace(email)),
		Phone:   strings.TrimSpace(phone),
		Address: strings.TrimSpace(address),
	}

	if len(d.Name) < 2 {
		return d, &ErrDetails{"Please give us your name."}
	}
	if !emailish.MatchString(d.Email) {
		return d, &ErrDetails{"That email address doesn't look right."}
	}
	// The school rings people when plans change, so this is not optional.
	if digits(d.Phone) < 8 {
		return d, &ErrDetails{"Please give us a phone number we can reach you on."}
	}
	return d, nil
}

func digits(s string) int {
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n
}

// FindOrCreateClient returns the client row for a guest, reused across their
// repeat bookings.
//
// It only ever matches a row with NOBODY behind it. Matching on email alone
// would let anyone who knows a customer's address book against that
// customer's account — and read their history through it. A registered
// customer's email gets a separate guest row instead.
func FindOrCreateClient(db *store.DB, tenantID string, d Details) (string, error) {
	var id string
	err := db.QueryRow(`
		SELECT id FROM clients
		WHERE tenant_id = ? AND lower(email) = ? AND user_id IS NULL`,
		tenantID, d.Email,
	).Scan(&id)

	if err == nil {
		// Keep the latest name and phone: people change numbers.
		_, err = db.Exec(
			"UPDATE clients SET name = ?, phone = ?, address = coalesce(?, address) WHERE id = ?",
			d.Name, nullIfBlank(d.Phone), nullIfBlank(d.Address), id)
		return id, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	id = domain.NewID()
	_, err = db.Exec(`
		INSERT INTO clients (id, tenant_id, user_id, name, email, phone, address)
		VALUES (?, ?, NULL, ?, ?, ?, ?)`,
		id, tenantID, d.Name, d.Email, nullIfBlank(d.Phone), nullIfBlank(d.Address))
	return id, err
}

func nullIfBlank(s string) any {
	if s == "" {
		return nil
	}
	return s
}
