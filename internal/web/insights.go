package web

import (
	"net/http"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
)

type insightsView struct {
	Title      string
	SchoolName string
	Staff      Staff
	Nav        string
	booking.Insights
}

// handleInsights is the owner's answer to "how is the business going".
//
// It exists because the analytics tool did not work as one. Sent to
// PostHog, the owner of a four-instructor school found a product built
// for analysts: everything was there and nothing said which numbers
// mattered. This page is the opposite trade — a handful of figures,
// each with a sentence saying what it means and what to do about it.
//
// Owner-only, like the settings page: it names what every instructor
// earns the school, which is not an instructor's business.
func (s *Server) handleInsights(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, schoolName, tz, _ := s.tenant()

	in, err := booking.MonthTo(s.db, st.TenantID, domain.TodayIn(tz, s.now()))
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't work out this month's figures.")
		return
	}

	s.renderApp(w, r, "insights", insightsView{
		Title:      "How it's going",
		SchoolName: schoolName,
		Staff:      st,
		Nav:        "insights",
		Insights:   in,
	}, "insights")
}
