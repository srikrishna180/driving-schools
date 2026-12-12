package web

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

// One learner: their details, their credit, every lesson they have had, and
// the note the instructor wrote after each one.
//
// The history is the point. On a return visit whoever is teaching them opens
// this page and sees what happened last time and who wrote it, which is why
// booking_notes carries client_id as well as booking_id — a person's whole
// history is one query rather than a join per lesson.
//
// booking_notes is staff-only, always. No customer-facing route may select
// from it: a note is written for whoever sees the person next, and shorthand
// read by the customer is how you get a complaint.

type clientNote struct {
	BookingID string
	Body      string
	Author    string
	WrittenAt string
	Edited    bool
}

type clientLesson struct {
	ID         string
	StartTime  string
	EndTime    string
	Price      float64
	Status     string
	Instructor string
	Address    string
	Note       *clientNote
	// Mine says whether the viewer taught this lesson, and so whether they
	// may write its note.
	Mine bool
}

type clientDetailView struct {
	Title      string
	SchoolName string
	Staff      Staff
	Nav        string

	ClientID string
	Name     string
	Email    string
	Phone    string
	Address  string
	Guest    bool
	Credit   float64

	Upcoming []clientLesson
	Past     []clientLesson
	// Taken is lessons that actually happened. len(Past) is not the same
	// number: it includes the ones they cancelled and the ones they did
	// not turn up to, and billing a learner "5 lessons taken" when two of
	// them never ran is the kind of figure somebody quotes back at you.
	Taken int

	Message string
	Error   string
}

func (s *Server) handleClientDetail(w http.ResponseWriter, r *http.Request) {
	view, status, err := s.buildClientDetail(r, r.PathValue("id"), "", "")
	if err != nil {
		fail(w, r, status, "That learner doesn't exist.")
		return
	}
	s.renderApp(w, r, "client-detail", view, "clients")
}

func (s *Server) buildClientDetail(r *http.Request, clientID, message, errMsg string) (clientDetailView, int, error) {
	st := staffFrom(r)
	_, schoolName, tz, _ := s.tenant()

	v := clientDetailView{
		Title:      "Learner",
		SchoolName: schoolName,
		Staff:      st,
		Nav:        "clients",
		ClientID:   clientID,
		Message:    message,
		Error:      errMsg,
	}

	var email, phone, address sql.NullString
	var userID sql.NullString
	// Scoped to the tenant. A client id from another school answers "not
	// found", never "forbidden".
	err := s.db.QueryRow(`
		SELECT c.name, c.email, c.phone, c.address, c.user_id,
		       COALESCE((SELECT sum(amount) FROM account_credits
		                 WHERE client_id = c.id), 0)
		FROM clients c
		WHERE c.id = ? AND c.tenant_id = ?`, clientID, st.TenantID,
	).Scan(&v.Name, &email, &phone, &address, &userID, &v.Credit)

	if errors.Is(err, sql.ErrNoRows) {
		return v, http.StatusNotFound, err
	}
	if err != nil {
		return v, http.StatusInternalServerError, err
	}
	v.Email, v.Phone, v.Address = email.String, phone.String, address.String
	v.Guest = !userID.Valid

	lessons, err := s.lessonsFor(st, clientID, tz)
	if err != nil {
		return v, http.StatusInternalServerError, err
	}
	now := s.now()
	for _, l := range lessons {
		if l.Status == "confirmed" && !domain.IsPast(l.StartTime, tz, now) {
			v.Upcoming = append(v.Upcoming, l)
		} else {
			v.Past = append(v.Past, l)
			if l.Status == "completed" || l.Status == "confirmed" {
				v.Taken++
			}
		}
	}
	return v, http.StatusOK, nil
}

// lessonsFor reads a learner's whole history, newest first, with each
// lesson's note attached.
func (s *Server) lessonsFor(st Staff, clientID, tz string) ([]clientLesson, error) {
	rows, err := s.db.Query(`
		SELECT b.id, b.start_time, b.end_time, b.price, b.status,
		       COALESCE(i.name, ''), COALESCE(b.service_address, ''),
		       b.instructor_id,
		       COALESCE(n.body, ''), COALESCE(a.name, ''),
		       COALESCE(n.created_at, ''), n.updated_at IS NOT NULL
		FROM bookings b
		LEFT JOIN instructors i ON i.id = b.instructor_id
		LEFT JOIN booking_notes n ON n.booking_id = b.id
		LEFT JOIN instructors a ON a.id = n.author_instructor_id
		WHERE b.client_id = ? AND b.tenant_id = ?
		ORDER BY b.start_time DESC`, clientID, st.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []clientLesson
	for rows.Next() {
		var l clientLesson
		var instructorID, body, author, written string
		var edited bool
		if err := rows.Scan(&l.ID, &l.StartTime, &l.EndTime, &l.Price, &l.Status,
			&l.Instructor, &l.Address, &instructorID,
			&body, &author, &written, &edited); err != nil {
			return nil, err
		}
		l.Mine = st.IsOwner() || instructorID == st.InstructorID
		if body != "" {
			l.Note = &clientNote{
				BookingID: l.ID, Body: body, Author: author,
				WrittenAt: written, Edited: edited,
			}
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// handleSaveNote writes the note for one appointment.
//
// One note per booking, enforced by a unique index, so "the note for this
// visit" is unambiguous — saving again edits rather than appending. An
// instructor may only write on a lesson they taught; the owner may write on
// any, because they cover and they answer complaints.
func (s *Server) handleSaveNote(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	bookingID := r.PathValue("id")
	body := strings.TrimSpace(r.FormValue("note"))

	var clientID, instructorID string
	err := s.db.QueryRow(`SELECT client_id, instructor_id FROM bookings
	                      WHERE id = ? AND tenant_id = ?`, bookingID, st.TenantID).
		Scan(&clientID, &instructorID)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, r, http.StatusNotFound, "That booking doesn't exist.")
		return
	}
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't save that note.")
		return
	}

	// Checked in the handler, not by hiding the textarea.
	if !st.IsOwner() && instructorID != st.InstructorID {
		fail(w, r, http.StatusNotFound, "That booking doesn't exist.")
		return
	}

	if body == "" {
		// Clearing a note is deleting it. An empty note row would read as
		// "seen, nothing to say", which is a different claim.
		_, err = s.db.Exec("DELETE FROM booking_notes WHERE booking_id = ?", bookingID)
	} else {
		_, err = s.db.Exec(`
			INSERT INTO booking_notes (id, tenant_id, booking_id, client_id,
			                           author_instructor_id, body)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(booking_id) DO UPDATE SET
			  body = excluded.body,
			  author_instructor_id = excluded.author_instructor_id,
			  updated_at = CURRENT_TIMESTAMP`,
			domain.NewID(), st.TenantID, bookingID, clientID, st.InstructorID, body)
	}
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't save that note.")
		return
	}

	view, status, err := s.buildClientDetail(r, clientID, "Note saved.", "")
	if err != nil {
		fail(w, r, status, "Couldn't reload that learner.")
		return
	}
	renderNamed(w, r, "client-lessons", view, http.StatusOK)
}
