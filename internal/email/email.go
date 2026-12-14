// Package email sends the handful of messages this app owes people.
//
// Three rules, all of which have bitten this codebase before:
//
//  1. Sending NEVER returns an error into a caller's failure path. A booking
//     that has committed must not be reported as failed because an email
//     bounced — the customer has paid and the slot is theirs either way.
//  2. With no API key configured, messages are logged rather than sent. That
//     is the intended state in development and for a customer who has not
//     set email up yet. It is not a failure and must not look like one.
//  3. Nothing here is called inside a transaction. Mail goes out after the
//     thing it describes has committed, so a slow provider cannot hold a
//     write lock open.
package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Message is one email.
type Message struct {
	To      string
	Subject string
	// Plain text only. Every message this app sends is a short factual
	// notice, and HTML mail would mean maintaining two bodies and fighting
	// a decade of client quirks for no benefit to the reader.
	Body string
}

// Sender delivers messages. An interface so a test can assert what would
// have been sent without a network.
type Sender interface {
	Send(ctx context.Context, m Message)
}

// Resend delivers through resend.com.
type Resend struct {
	APIKey  string
	From    string
	ReplyTo string
	Client  *http.Client
}

// New returns a sender for the configuration given.
//
// With no key or no from-address it returns a logger, not an error: a clone
// that has not set email up should still take bookings.
func New(apiKey, from, replyTo string) Sender {
	if apiKey == "" || from == "" {
		slog.Info("email not configured; messages will be logged instead of sent")
		return &LogOnly{}
	}
	return &Resend{
		APIKey:  apiKey,
		From:    from,
		ReplyTo: replyTo,
		// A provider that hangs must not hold a goroutine forever.
		Client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Send delivers a message, swallowing every failure into a log line.
func (r *Resend) Send(ctx context.Context, m Message) {
	payload := map[string]any{
		"from":    r.From,
		"to":      []string{m.To},
		"subject": m.Subject,
		"text":    m.Body,
	}
	if r.ReplyTo != "" {
		payload["reply_to"] = r.ReplyTo
	}

	body, err := json.Marshal(payload)
	if err != nil {
		slog.Error("email could not be encoded", "to", redact(m.To), "err", err)
		return
	}

	req, err := http.NewRequestWithContext(ctx, "POST",
		"https://api.resend.com/emails", bytes.NewReader(body))
	if err != nil {
		slog.Error("email request could not be built", "err", err)
		return
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := r.Client.Do(req)
	if err != nil {
		// Logged and dropped. Retrying here would block the request that
		// triggered it; a bounced confirmation is a support call, not a
		// lost booking.
		slog.Error("email send failed", "to", redact(m.To), "subject", m.Subject, "err", err)
		return
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 {
		slog.Error("email rejected by provider",
			"to", redact(m.To), "subject", m.Subject, "status", res.StatusCode)
		return
	}
	slog.Info("email sent", "to", redact(m.To), "subject", m.Subject)
}

// LogOnly prints what would have been sent.
type LogOnly struct{}

func (LogOnly) Send(_ context.Context, m Message) {
	slog.Info("email (not configured, logging only)",
		"to", redact(m.To), "subject", m.Subject, "body", m.Body)
}

// redact keeps an address recognisable in a log without writing it in full.
//
// Logs get shipped to third parties and read by people who have no business
// with a customer list, so "j***@example.com" is enough to match up a
// support call without turning the log into one.
func redact(address string) string {
	local, domain, ok := strings.Cut(address, "@")
	if !ok || local == "" {
		return "***"
	}
	return local[:1] + "***@" + domain
}

/* ------------------------------------------------------- the messages */

// Booking is the subset of a booking these messages describe.
type Booking struct {
	ClientName  string
	ClientEmail string
	SchoolName  string
	StartTime   string // already formatted for reading
	Price       float64
	Address     string
	ManageURL   string

	// PayOnTheDay marks a booking nobody has paid for yet — one taken
	// over the phone, where the instructor collects on the day. The
	// confirmation said "Amount paid" regardless, which told a learner
	// they had settled a lesson they still owe for. That is the kind of
	// thing people quote back at you on the doorstep.
	PayOnTheDay bool

	// Which gearbox, already in the words the school uses. Empty where
	// the school does not ask. Worth saying back: a learner who booked
	// manual and is sent an automatic has lost the hour, and the
	// confirmation is their chance to catch it.
	Transmission string
}

// Confirmation tells someone their booking is made.
func Confirmation(b Booking, bookingWord string) Message {
	var body strings.Builder
	fmt.Fprintf(&body, "Hi %s,\n\n", firstName(b.ClientName))
	fmt.Fprintf(&body, "Your %s with %s is confirmed for %s.\n",
		bookingWord, b.SchoolName, b.StartTime)
	if b.Transmission != "" {
		fmt.Fprintf(&body, "\nTransmission: %s\n", b.Transmission)
	}
	if b.Address != "" {
		fmt.Fprintf(&body, "\nWe'll come to you at:\n%s\n", b.Address)
	}
	if b.PayOnTheDay {
		fmt.Fprintf(&body, "\nAmount due: $%.2f, payable to your instructor on the day.\n", b.Price)
	} else {
		fmt.Fprintf(&body, "\nAmount paid: $%.2f\n", b.Price)
	}
	if b.ManageURL != "" {
		// The guest's only way back to their own booking — they have no
		// account to sign into.
		fmt.Fprintf(&body, "\nNeed to change or cancel it?\n%s\n", b.ManageURL)
	}
	fmt.Fprintf(&body, "\n%s\n", b.SchoolName)

	return Message{
		To:      b.ClientEmail,
		Subject: fmt.Sprintf("Your %s is confirmed — %s", bookingWord, b.StartTime),
		Body:    body.String(),
	}
}

// Cancellation tells someone their booking is off, and what happened to
// their money. The money is the part they actually want to know.
func Cancellation(b Booking, bookingWord string, fee, credited, balance float64,
	bySchool bool, reason string) Message {

	var body strings.Builder
	fmt.Fprintf(&body, "Hi %s,\n\n", firstName(b.ClientName))

	if bySchool {
		fmt.Fprintf(&body, "We're sorry — we've had to cancel your %s on %s.\n",
			bookingWord, b.StartTime)
		if reason != "" {
			fmt.Fprintf(&body, "\nReason: %s\n", reason)
		}
	} else {
		fmt.Fprintf(&body, "Your %s on %s has been cancelled.\n", bookingWord, b.StartTime)
	}

	if fee > 0 {
		fmt.Fprintf(&body, "\nA cancellation fee of $%.2f applied, and $%.2f has been "+
			"credited to your account.\n", fee, credited)
	} else if credited > 0 {
		fmt.Fprintf(&body, "\n$%.2f has been credited to your account in full.\n", credited)
	}
	fmt.Fprintf(&body, "Your balance is now $%.2f.\n", balance)
	fmt.Fprintf(&body, "\n%s\n", b.SchoolName)

	return Message{
		To:      b.ClientEmail,
		Subject: fmt.Sprintf("Your %s on %s is cancelled", bookingWord, b.StartTime),
		Body:    body.String(),
	}
}

// firstName is what a greeting should use. "Hi Jordan" reads like a person
// wrote it; "Hi Jordan Reilly" reads like a mail merge.
func firstName(full string) string {
	if first, _, ok := strings.Cut(strings.TrimSpace(full), " "); ok {
		return first
	}
	return strings.TrimSpace(full)
}

// Reminder is the note that goes out the day before.
//
// Deliberately shorter than the confirmation and deliberately not a second
// copy of it: the reader already booked this and has had the confirmation.
// What they need now is when, where, and who — and the chance to tell us
// if it no longer suits, because an empty slot we know about is worth far
// more than a no-show.
// when is "today" or "tomorrow", decided by the caller against the
// school's timezone. It is not inferred from the lead time: a reminder
// sent at 3am for a lesson at 11pm is nineteen hours away and still today,
// and telling somebody their lesson is tomorrow when it is this evening is
// how they miss it.
func Reminder(b Booking, bookingWord, instructor, when string) Message {
	var body strings.Builder
	fmt.Fprintf(&body, "Hi %s,\n\n", firstName(b.ClientName))
	fmt.Fprintf(&body, "A reminder that your %s is %s, %s.\n", bookingWord, when, b.StartTime)
	if instructor != "" {
		fmt.Fprintf(&body, "\nYou're with %s.\n", instructor)
	}
	if b.Address != "" {
		fmt.Fprintf(&body, "\nWe'll collect you from:\n%s\n", b.Address)
	}
	if b.ManageURL != "" {
		fmt.Fprintf(&body, "\nNeed to change or cancel it?\n%s\n", b.ManageURL)
	} else {
		fmt.Fprintf(&body, "\nIf it no longer suits, please let us know as early as you can.\n")
	}
	fmt.Fprintf(&body, "\n%s\n", b.SchoolName)

	return Message{
		To:      b.ClientEmail,
		Subject: fmt.Sprintf("Reminder: your %s is %s", bookingWord, when),
		Body:    body.String(),
	}
}

// SlotOpened tells somebody on the waiting list that a day they wanted
// has freed up.
//
// Deliberately vague about which time: by the moment they read this,
// somebody else may have taken it, and naming a time they then cannot
// have is worse than sending them to look. The link is the useful part.
func SlotOpened(to, clientName, schoolName, bookingWord, dateLabel, bookURL string) Message {
	var body strings.Builder
	fmt.Fprintf(&body, "Hi %s,\n\n", firstName(clientName))
	fmt.Fprintf(&body, "A %s has come free on %s, which you asked to hear about.\n",
		bookingWord, dateLabel)
	if bookURL != "" {
		fmt.Fprintf(&body, "\nBook it here:\n%s\n", bookURL)
	}
	body.WriteString("\nFirst to book gets it, so it may go quickly.\n")
	fmt.Fprintf(&body, "\n%s\n", schoolName)

	return Message{
		To:      to,
		Subject: fmt.Sprintf("A %s has come free on %s", bookingWord, dateLabel),
		Body:    body.String(),
	}
}

// Moved tells someone their booking is now at a different time.
//
// A reschedule used to send nothing at all. The booking changed in the
// database and the only record the customer held — the confirmation
// email naming the old time — silently became wrong. Someone who moved
// a lesson weeks ahead had nothing to check it against, and the
// likeliest outcome is turning up on the old date.
//
// Both times are stated. "Your lesson has moved" invites the question
// "moved from what?", and a customer who moved two bookings needs to
// know which one this is about. The old time first, struck through in
// prose rather than markup, because these are plain-text emails.
func Moved(b Booking, bookingWord, previousStart string) Message {
	var body strings.Builder
	fmt.Fprintf(&body, "Hi %s,\n\n", firstName(b.ClientName))
	fmt.Fprintf(&body, "Your %s with %s has been moved.\n\n", bookingWord, b.SchoolName)
	fmt.Fprintf(&body, "Was:\t%s\n", previousStart)
	fmt.Fprintf(&body, "Now:\t%s\n", b.StartTime)

	if b.Transmission != "" {
		fmt.Fprintf(&body, "\nTransmission: %s\n", b.Transmission)
	}
	if b.Address != "" {
		fmt.Fprintf(&body, "\nWe'll come to you at:\n%s\n", b.Address)
	}

	// Deliberately not restating the price. Moving a booking keeps its
	// id, its price and its payment — naming an amount again reads as a
	// second charge, which is the one thing a customer fears when an
	// email about money arrives unprompted.
	if b.ManageURL != "" {
		fmt.Fprintf(&body, "\nNeed to change it again?\n%s\n", b.ManageURL)
	}
	fmt.Fprintf(&body, "\n%s\n", b.SchoolName)

	return Message{
		To: b.ClientEmail,
		// The new time is in the subject so the inbox list alone answers
		// "when is it now?" without opening anything.
		Subject: fmt.Sprintf("Your %s has moved to %s", bookingWord, b.StartTime),
		Body:    body.String(),
	}
}
