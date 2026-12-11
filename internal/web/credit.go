package web

import (
	"github.com/srikrishna180/driving-schools/internal/domain"
	"net/http"

	"github.com/srikrishna180/driving-schools/internal/booking"
)

// The credit ledger.
//
// Credits are a ledger, not a balance column: debits are stored as negative
// amounts, so the balance is a plain SUM and the history explains it. This
// page is that history — "why is my balance $140" has an answer the customer
// can read rather than a number they have to trust.

type creditEntry struct {
	Amount    float64
	Note      string
	Kind      string
	NonCash   bool
	CreatedAt string
	// Running is the balance after this entry, newest-first down the page.
	Running float64
}

type creditView struct {
	Title      string
	SchoolName string
	Customer   Customer
	Nav        string
	Balance    float64
	Entries    []creditEntry
}

func (s *Server) handleMyCredit(w http.ResponseWriter, r *http.Request) {
	c := customerFrom(r)
	_, schoolName, tz, _ := s.tenant()

	rows, err := s.db.Query(`
		SELECT amount, COALESCE(note, ''), COALESCE(type, ''),
		       COALESCE(non_cash, 0), COALESCE(created_at, '')
		FROM account_credits
		WHERE client_id = ?
		ORDER BY created_at ASC, rowid ASC`, c.ClientID)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load your credit.")
		return
	}
	defer rows.Close()

	var entries []creditEntry
	running := 0.0
	for rows.Next() {
		var e creditEntry
		if err := rows.Scan(&e.Amount, &e.Note, &e.Kind, &e.NonCash, &e.CreatedAt); err != nil {
			fail(w, r, http.StatusInternalServerError, "Couldn't load your credit.")
			return
		}
		// Accumulated oldest-first so each line shows the balance as it
		// stood then, which is what makes the list explain the total.
		running = round2(running + e.Amount)
		e.Running = running

		// Stored as a UTC instant; shown in the school's zone. Printing
		// the stored date put credit issued before 10am on the day before.
		e.CreatedAt = domain.FromSQLStamp(e.CreatedAt, tz)
		entries = append(entries, e)
	}

	// Shown newest first, which is the order people look for.
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}

	s.renderApp(w, r, "my-credit", creditView{
		Title:      "Your credit",
		SchoolName: schoolName,
		Customer:   c,
		Nav:        "credit",
		Balance:    running,
		Entries:    entries,
	}, "credit")
}

// handleJoinWaitlist records that somebody wants a day that is full.
//
// The point of the waitlist is that a cancellation finds a taker: cancelling
// notifies everyone waiting on that instructor and date, and the entry is
// marked notified so a second cancellation the same day does not email
// again.
func (s *Server) handleJoinWaitlist(w http.ResponseWriter, r *http.Request) {
	c := customerFrom(r)
	instructorID := r.FormValue("instructor")
	date := r.FormValue("date")

	if instructorID == "" || date == "" {
		fail(w, r, http.StatusBadRequest, "Pick an instructor and a day first.")
		return
	}

	if err := booking.JoinWaitlist(s.db, c.TenantID, instructorID, c.ClientID, date); err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't add you to the waiting list.")
		return
	}

	// Idempotent, so saying it twice is honest either way.
	renderNamed(w, r, "waitlist-joined", date, http.StatusOK)
}
