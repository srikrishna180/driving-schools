package web

import (
	"net/http"

	"github.com/srikrishna180/driving-schools/internal/booking"
)

type activityView struct {
	Title      string
	SchoolName string
	Staff      Staff
	Nav        string
	Rows       []booking.Activity
}

// handleActivity shows who changed what.
//
// Owner-only, and 404 rather than 403 for anyone else: the log names
// customers and staff across the whole school, which is not an individual
// instructor's business.
func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, schoolName, _, _ := s.tenant()

	rows, err := booking.RecentActivity(s.db, st.TenantID, 200)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load the activity log.")
		return
	}

	s.renderApp(w, r, "activity", activityView{
		Title:      "Activity",
		SchoolName: schoolName,
		Staff:      st,
		Nav:        "activity",
		Rows:       rows,
	}, "activity")
}
