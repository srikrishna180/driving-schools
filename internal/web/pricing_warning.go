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
	staff, err := s.bookableStaff(tenantID)
	if err != nil {
		// A warning that cannot be computed is not worth failing a page
		// the owner came to for something else.
		return nil
	}
	return s.school().PriceAnomalies(staff)
}

// bookableStaff is who the booking page will actually offer. Both
// warnings read it from here so they cannot disagree about who counts.
func (s *Server) bookableStaff(tenantID string) ([]config.Instructor, error) {
	rows, err := s.db.Query(`
		SELECT name, hourly_rate FROM instructors
		WHERE tenant_id = ? AND deactivated_at IS NULL AND takes_bookings = 1
		ORDER BY name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var staff []config.Instructor
	for rows.Next() {
		var i config.Instructor
		if err := rows.Scan(&i.Name, &i.Rate); err != nil {
			return nil, err
		}
		staff = append(staff, i)
	}
	return staff, rows.Err()
}

// unchargeable warns about lessons priced at something no card can be
// charged — in practice an hourly rate of zero.
//
// It is on the same two screens for the same reason, but it matters
// more than the anomaly above: a lesson that is merely mispriced still
// sells, where this one takes the learner to the card form and fails
// there. Nothing is written down when that happens, so without this
// the first symptom is a quiet week.
func (s *Server) unchargeable(tenantID string) []config.Unchargeable {
	staff, err := s.bookableStaff(tenantID)
	if err != nil {
		return nil
	}
	return s.school().UnchargeableServices(staff)
}
