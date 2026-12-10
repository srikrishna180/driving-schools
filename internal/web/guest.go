package web

import (
	"errors"
	"net/http"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/guest"
)

type guestView struct {
	Title      string
	SchoolName string
	Booking    guest.Booking
	Policy     string
	CanCancel  bool
	Message    string
	Error      string
}

// handleGuestBooking shows a guest their own booking.
//
// Reached only through the signed link in their confirmation email — they
// have no account to sign into. The token is checked here AND on the cancel
// action below: a loader passing says nothing about a POST.
func (s *Server) handleGuestBooking(w http.ResponseWriter, r *http.Request) {
	_, schoolName, tz, _ := s.tenant()

	b, err := guest.Resolve(s.db, s.secret, r.PathValue("id"), r.URL.Query().Get("token"))
	if err != nil {
		if errors.Is(err, guest.ErrNotFound) {
			// The same answer for a bad token, a missing booking, and one
			// belonging to a registered customer. Distinguishing them would
			// be a way to discover which bookings exist.
			http.NotFound(w, r)
			return
		}
		fail(w, r, http.StatusInternalServerError, "Couldn't load that booking.")
		return
	}

	renderPublic(w, r, "guest-booking", guestView{
		Title:      "Your " + "lesson",
		SchoolName: schoolName,
		Booking:    b,
		// Only a confirmed booking still in the future can be called off.
		CanCancel: b.Status == "confirmed" && !domain.IsPast(b.StartTime, tz, s.now()),
	}, s.site(r, "", "", ""))
}
