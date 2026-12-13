package web

import "github.com/srikrishna180/driving-schools/internal/config"

// priceAnomalies warns about lessons that get cheaper the longer they
// are.
//
// Shown on both screens that can cause it — the shop sets fixed prices,
// settings sets the hourly rate the rest follow — because the owner
// editing either one cannot see the other, and the booking page will
// happily sell whatever the two of them add up to.
//
// Only staff who take bookings: a rate on somebody who is not on the
// booking page prices nothing, and a warning about a lesson nobody can
// book is noise.
func (s *Server) priceAnomalies(tenantID string) []config.PriceAnomaly {
	rows, err := s.db.Query(`
		SELECT name, hourly_rate FROM instructors
		WHERE tenant_id = ? AND deactivated_at IS NULL AND takes_bookings = 1
		ORDER BY name`, tenantID)
	if err != nil {
		// A warning that cannot be computed is not worth failing a page
		// the owner came to for something else.
		return nil
	}
	defer rows.Close()

	var staff []config.Instructor
	for rows.Next() {
		var i config.Instructor
		if err := rows.Scan(&i.Name, &i.Rate); err != nil {
			return nil
		}
		staff = append(staff, i)
	}
	return s.school().PriceAnomalies(staff)
}
