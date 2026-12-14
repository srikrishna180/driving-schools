package web

import "github.com/srikrishna180/driving-schools/internal/guest"

// manageURLFor is the link in a confirmation email that lets the
// customer change or cancel the lesson.
//
// Which link depends on who bought it, and getting this wrong is not
// cosmetic. The signed guest link deliberately resolves ONLY a booking
// whose client has nobody behind it — honouring it for someone with an
// account would be a second, weaker way into a real account. So sending
// that link to a signed-in customer produces a 404 on their own
// booking: the security rule working exactly as intended, on a link
// they should never have been given.
//
// Every confirmation used to carry the guest link regardless. A
// customer who signed in with Google got an email whose only action
// could not work.
//
// Account holders get /my-bookings, which also means no HMAC token in
// the email at all — one less credential sitting in an inbox, and a
// link that still works after the token scheme changes.
func (s *Server) manageURLFor(clientID, bookingID string) string {
	var hasAccount bool
	if err := s.db.QueryRow(`SELECT user_id IS NOT NULL FROM clients WHERE id = ?`,
		clientID).Scan(&hasAccount); err != nil {
		// Unknown: send the guest link. It fails closed — a guest link
		// against an account booking is refused — where guessing the
		// other way would email a working link to the wrong assumption.
		return guest.URL(s.appURL, s.secret, bookingID)
	}
	if hasAccount {
		return s.appURL + "/my-bookings"
	}
	return guest.URL(s.appURL, s.secret, bookingID)
}
