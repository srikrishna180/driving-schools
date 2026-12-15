package web

import (
	"database/sql"
	"errors"
	"github.com/srikrishna180/driving-schools/internal/config"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/hx"
	"github.com/srikrishna180/driving-schools/internal/schedule"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Settings.
//
// Owner-only, enforced at the route. CLAUDE.md records why that matters:
// instructors used to see every colleague's hourly rate and email here,
// disabled in the markup so the action refused their submit — but the data
// was still on screen and in the response. Hiding a field in the template is
// not enough; it must not be sent.
//
// The cancellation scale is shown but not editable. It is the same text as
// the published terms of service, so changing it is a deploy and a notice to
// customers, not a setting somebody clicks — see internal/config.

type staffSetting struct {
	ID          string
	Name        string
	Email       string
	Role        string
	HourlyRate  float64
	Deactivated bool
	// Self marks the viewer's own row, which cannot be removed: removing
	// yourself would lock the school out of its own settings.
	Self bool

	// What this person can teach in, as tickboxes. Empty list = the
	// school does not ask.
	Transmissions []transmissionTick
}

// transmissionTick is one gearbox option against one instructor.
type transmissionTick struct {
	Value string
	Label string
	On    bool
}

type settingsView struct {
	Title      string
	SchoolName string
	Staff      Staff
	Nav        string

	Timezone string
	Team     []staffSetting

	// The published scale, for display.
	Cancellation []booking.Tier
	NoticeWindow float64

	// Every signed-in person can change their own password, so this
	// card is the one part of the page a non-owner sees.
	Password passwordCard

	// Raising a rate here can make a fixed price on the shop page stop
	// being a discount, and the owner cannot see that page from this one.
	PriceWarnings []config.PriceAnomaly
	Unchargeable  []config.Unchargeable

	// The scheduling numbers that used to need a developer and a deploy.
	Rules booking.Rules

	Message string
	Error   string

	// Set when removing somebody would strand lessons they are still
	// booked for. Removal used to go straight through: their working
	// week was cleared and their sign-in taken away while confirmed
	// lessons stayed pointing at them, so learners kept an appointment
	// with somebody who could no longer turn up and were never told.
	//
	// The same two-step the whole-day time-off screen already uses.
	RemovalClashes []schedule.Clash
	RemovalTarget  string
	RemovalName    string
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	view, err := s.buildSettings(r, "", "")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load settings.")
		return
	}
	s.renderApp(w, r, "settings", view, "settings")
}

func (s *Server) buildSettings(r *http.Request, message, errMsg string) (settingsView, error) {
	st := staffFrom(r)
	_, schoolName, tz, err := s.tenant()
	if err != nil {
		return settingsView{}, err
	}

	live := s.school()

	v := settingsView{
		Title:         "Settings",
		SchoolName:    schoolName,
		Staff:         st,
		Nav:           "settings",
		Timezone:      tz,
		Message:       message,
		Error:         errMsg,
		Password:      s.passwordCardFor(st.ID, st.Email),
		PriceWarnings: s.priceAnomalies(st.TenantID),
		Unchargeable:  s.unchargeable(st.TenantID),
		Rules: booking.Rules{
			MinimumNoticeHours:  live.MinimumNoticeHours,
			BookingWindowDays:   live.BookingWindowDays,
			TravelBufferMinutes: live.TravelBufferMinutes,
		},
	}

	// An instructor reaches this page for one thing: their own
	// password. Everything below names colleagues, their hourly rates
	// and the fee schedule, which is the owner's business.
	//
	// The guard is here and not in the template. Hiding a card still
	// renders the data into the page, where anybody can read it.
	if !st.IsOwner() {
		return v, nil
	}

	// Read with their ids, so each row can be edited in place. Widest
	// window first: that is how the terms are written and read, even
	// though the fee maths wants them the other way round.
	tiers, err := booking.Tiers(s.db, st.TenantID)
	if err != nil {
		slog.Error("settings: could not read the cancellation scale", "err", err)
	}
	for i := 0; i < len(tiers); i++ {
		for j := i + 1; j < len(tiers); j++ {
			if tiers[j].WithinHours > tiers[i].WithinHours {
				tiers[i], tiers[j] = tiers[j], tiers[i]
			}
		}
	}
	v.Cancellation = tiers
	v.NoticeWindow = domain.NoticeWindow(domain.CancellationPolicy{Tiers: s.school().CancellationTiers})

	// Deactivated staff are listed too: history keeps naming them, and
	// taking somebody back has to be possible from here.
	rows, err := s.db.Query(`
		SELECT id, name, COALESCE(email, ''), role, hourly_rate,
		       deactivated_at IS NOT NULL, COALESCE(transmissions, '')
		FROM instructors WHERE tenant_id = ?
		ORDER BY deactivated_at IS NOT NULL, role != 'owner', name`, st.TenantID)
	if err != nil {
		return v, err
	}
	defer rows.Close()

	for rows.Next() {
		var m staffSetting
		var teaches string
		if err := rows.Scan(&m.ID, &m.Name, &m.Email, &m.Role,
			&m.HourlyRate, &m.Deactivated, &teaches); err != nil {
			return v, err
		}
		m.Self = m.ID == st.InstructorID
		for _, t := range s.cfg.Transmissions {
			m.Transmissions = append(m.Transmissions, transmissionTick{
				Value: t.Value, Label: t.Label,
				On: domain.TeachesTransmission(teaches, t.Value),
			})
		}
		v.Team = append(v.Team, m)
	}
	return v, rows.Err()
}

func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)

	redraw := func(message, errMsg string, status int) {
		view, err := s.buildSettings(r, message, errMsg)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "Couldn't load settings.")
			return
		}
		renderNamed(w, r, "settings", view, status)
	}

	switch r.FormValue("intent") {

	case "school":
		name := strings.TrimSpace(r.FormValue("name"))
		if name == "" {
			redraw("", "The school needs a name.", http.StatusBadRequest)
			return
		}
		tz := strings.TrimSpace(r.FormValue("timezone"))
		// A zone the machine cannot resolve would silently fall back and
		// shift every displayed time, so it is checked before saving.
		if !domain.KnownZone(tz) {
			redraw("", "That timezone isn't one this server knows.", http.StatusBadRequest)
			return
		}
		if _, err := s.db.Exec(`UPDATE tenants SET name = ?, timezone = ? WHERE id = ?`,
			name, tz, st.TenantID); err != nil {
			redraw("", "Couldn't save that.", http.StatusInternalServerError)
			return
		}
		booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
			"settings.school", "School details changed", "tenant", st.TenantID, s.now())
		redraw("Saved.", "", http.StatusOK)

	case "tier":
		// Add or edit one step of the cancellation scale.
		hours, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("hours")), 64)
		if err != nil {
			redraw("", "Enter the notice window in hours.", http.StatusBadRequest)
			return
		}
		fee, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("fee")), 64)
		if err != nil {
			redraw("", "Enter the fee.", http.StatusBadRequest)
			return
		}
		feeType := domain.FeePercent
		if r.FormValue("feeType") == string(domain.FeeFlat) {
			feeType = domain.FeeFlat
		}

		err = booking.SaveTier(s.db, st.TenantID, r.FormValue("tier"), domain.FeeTier{
			WithinHours: hours, FeeType: feeType, FeeValue: fee,
		})
		if errors.Is(err, booking.ErrNoTier) {
			redraw("", "That rule isn't there any more.", http.StatusNotFound)
			return
		}
		if err != nil {
			// Validation messages describe the input, so they travel with
			// the rule that rejected them rather than being reworded here.
			redraw("", upperFirst(err.Error())+".", http.StatusBadRequest)
			return
		}
		s.catalogueChanged()
		booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
			"settings.cancellation", "Cancellation terms changed", "tenant", st.TenantID, s.now())
		redraw("Saved. The terms page says the same thing.", "", http.StatusOK)

	case "remove_tier":
		err := booking.DeleteTier(s.db, st.TenantID, r.FormValue("tier"))
		if errors.Is(err, booking.ErrNoTier) {
			redraw("", "That rule isn't there any more.", http.StatusNotFound)
			return
		}
		if err != nil {
			redraw("", "Couldn't remove that rule.", http.StatusInternalServerError)
			return
		}
		s.catalogueChanged()
		booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
			"settings.cancellation", "Cancellation terms changed", "tenant", st.TenantID, s.now())
		redraw("Removed. The terms page says the same thing.", "", http.StatusOK)

	case "add_staff":
		// Replaces invitations. See createStaffLogin for why a school
		// this size is better served by handing somebody a password
		// than by waiting on an email.
		err := s.createStaffLogin(st.TenantID, r.FormValue("name"), r.FormValue("email"),
			r.FormValue("password"), "instructor", s.now())
		if err != nil {
			redraw("", err.Error(), http.StatusUnprocessableEntity)
			return
		}
		booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
			"staff.created", "Added "+strings.TrimSpace(r.FormValue("name"))+" to the team",
			"instructor", "", s.now())
		redraw(strings.TrimSpace(r.FormValue("name"))+" can sign in now. "+
			"Give them the password you just set — they can change it from Settings.",
			"", http.StatusOK)
		return

	case "reset_staff_password":
		// The owner creates these logins, so the owner has to be able
		// to rescue one. See resetStaffPassword.
		target := r.FormValue("instructor")
		if err := s.resetStaffPassword(st.TenantID, target,
			r.FormValue("password"), s.now()); err != nil {
			redraw("", err.Error(), http.StatusUnprocessableEntity)
			return
		}
		var name string
		s.db.QueryRow(`SELECT name FROM instructors WHERE id = ? AND tenant_id = ?`,
			target, st.TenantID).Scan(&name)
		booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
			"staff.password_reset", "Reset the password for "+name,
			"instructor", target, s.now())
		redraw(name+" can sign in with the new password. "+
			"They have been signed out everywhere else.", "", http.StatusOK)
		return

	case "transmissions":
		// Which gearboxes this instructor can teach in. Owner-only, like
		// everything else on this page.
		id := r.FormValue("instructor")
		var picked []string
		for _, t := range s.cfg.Transmissions {
			if r.FormValue("tx-"+t.Value) != "" {
				picked = append(picked, t.Value)
			}
		}
		// Every box unticked would mean "teaches nothing", which empties
		// this person's calendar silently. Almost always a slip, and the
		// honest reading is "no restriction" — so store empty, which is
		// what an instructor who has never been asked already has.
		stored := domain.JoinTransmissions(picked)
		if _, err := s.db.Exec(`UPDATE instructors SET transmissions = ?
		                        WHERE id = ? AND tenant_id = ?`,
			nullIfBlank(stored), id, st.TenantID); err != nil {
			redraw("", "Couldn't save that.", http.StatusInternalServerError)
			return
		}
		booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
			"settings.transmissions", "Changed what an instructor teaches in",
			"instructor", id, s.now())
		if stored == "" {
			redraw("Saved — no transmission restriction.", "", http.StatusOK)
		} else {
			redraw("Saved.", "", http.StatusOK)
		}

	case "rules":
		notice, errN := strconv.ParseFloat(strings.TrimSpace(r.FormValue("notice")), 64)
		window, errW := strconv.Atoi(strings.TrimSpace(r.FormValue("window")))
		buffer, errB := strconv.Atoi(strings.TrimSpace(r.FormValue("buffer")))
		if errN != nil || errW != nil || errB != nil {
			redraw("", "Those all have to be numbers.", http.StatusBadRequest)
			return
		}

		rules := booking.Rules{
			MinimumNoticeHours:  notice,
			BookingWindowDays:   window,
			TravelBufferMinutes: buffer,
		}
		// Checked before saving rather than after: a combination that
		// empties the calendar looks like an outage, and the owner who
		// set it is the last person who would suspect a setting.
		if msg := booking.ValidateRules(rules); msg != "" {
			redraw("", msg, http.StatusBadRequest)
			return
		}
		if err := booking.SaveRules(s.db, st.TenantID, rules); err != nil {
			redraw("", "Couldn't save those.", http.StatusInternalServerError)
			return
		}
		s.catalogueChanged()
		booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
			"settings.rules", "Changed the booking rules", "", "", s.now())
		redraw("Saved. The booking page uses these straight away.", "", http.StatusOK)

	case "rate":
		id := r.FormValue("instructor")
		rate, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("rate")), 64)
		if err != nil || rate < 0 {
			redraw("", "An hourly rate has to be a number.", http.StatusBadRequest)
			return
		}
		// Zero used to save happily and price every lesson at $0.00,
		// which Stripe will not open a payment for — so the booking page
		// kept advertising the lesson and failed at the card form. A
		// learner who gets that far and leaves is indistinguishable from
		// one who never came, so nobody would have found out.
		if rate == 0 {
			redraw("", "An hourly rate has to be more than zero — at $0 "+
				"every lesson prices at nothing and nobody can book.",
				http.StatusBadRequest)
			return
		}
		if _, err := s.db.Exec(`UPDATE instructors SET hourly_rate = ?
		                        WHERE id = ? AND tenant_id = ?`, rate, id, st.TenantID); err != nil {
			redraw("", "Couldn't save that rate.", http.StatusInternalServerError)
			return
		}
		// Existing bookings keep the price they were sold at: this changes
		// what the next booking costs, not what somebody already paid.
		booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
			"settings.rate", "Hourly rate changed to "+money(rate),
			"instructor", id, s.now())
		redraw("Rate saved. Bookings already taken keep their price.", "", http.StatusOK)

	case "remove":
		s.removeStaff(w, r, st, redraw)

	case "restore":
		id := r.FormValue("instructor")
		// Reactivates the existing row rather than inserting a second.
		// instructors_user_id_unique forbids that, and their past lessons
		// point at the original.
		if _, err := s.db.Exec(`UPDATE instructors SET deactivated_at = NULL
		                        WHERE id = ? AND tenant_id = ?`, id, st.TenantID); err != nil {
			redraw("", "Couldn't bring them back.", http.StatusInternalServerError)
			return
		}
		booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
			"staff.restored", "Brought back onto the team", "instructor", id, s.now())
		redraw("They're back on the team, with a blank working week.", "", http.StatusOK)

	case "remove_cancelling":
		// The owner chose to call the lessons off. Every one is a
		// *school* cancellation — full credit, no fee, and each learner
		// is told. None of this is their doing.
		id := r.FormValue("instructor")
		zone := s.timezone()
		today := domain.TodayIn(zone, s.now())
		res, err := booking.CancelForLeave(s.db, id, today, theEndOfTime,
			actorFor(st), s.now(), zone, s.school().CancellationTiers)
		if err != nil {
			redraw("", "Couldn't cancel their lessons.", http.StatusInternalServerError)
			return
		}
		for _, out := range res.Done {
			s.afterCancellation(r.Context(), out.BookingID, out)
		}
		r.Form.Set("confirmed", "1")
		s.removeStaffNoted(w, r, st, redraw, plural(res.Cancelled,
			"1 lesson cancelled and the learner credited.",
			"%d lessons cancelled and those learners credited."))

	case "transfer":
		s.transferOwnership(w, r, st, redraw)

	default:
		redraw("", "Unknown action.", http.StatusBadRequest)
	}
}

// removeStaff deactivates somebody.
//
// Never deletes the row: bookings, cancellations and the refund audit log
// reference it, and "who taught this lesson" has to stay answerable.
func (s *Server) removeStaff(w http.ResponseWriter, r *http.Request, st Staff,
	redraw func(string, string, int)) {
	s.removeStaffNoted(w, r, st, redraw, "")
}

// removeStaffNoted is removeStaff with a sentence about what was done to
// their lessons first, so one message covers both halves of the job.
func (s *Server) removeStaffNoted(w http.ResponseWriter, r *http.Request, st Staff,
	redraw func(string, string, int), note string) {

	id := r.FormValue("instructor")
	if id == st.InstructorID {
		redraw("", "You can't remove yourself. Transfer ownership first.", http.StatusBadRequest)
		return
	}

	var role string
	var already sql.NullString
	err := s.db.QueryRow(`SELECT role, deactivated_at FROM instructors
	                      WHERE id = ? AND tenant_id = ?`, id, st.TenantID).Scan(&role, &already)
	if errors.Is(err, sql.ErrNoRows) {
		redraw("", "That person isn't on the team.", http.StatusNotFound)
		return
	}
	if err != nil {
		redraw("", "Couldn't check that person.", http.StatusInternalServerError)
		return
	}
	if role == "owner" {
		// There is no database constraint stopping a school having two
		// owners or none, and either breaks every role check in the app.
		redraw("", "Transfer ownership before removing the owner.", http.StatusBadRequest)
		return
	}
	if already.Valid {
		redraw("", "They've already been removed.", http.StatusBadRequest)
		return
	}

	today := domain.TodayIn(s.timezone(), s.now())

	// Face the owner with what this strands before anything happens.
	// "confirmed" means they have seen the list and chosen to go on.
	if r.FormValue("confirmed") == "" {
		clashes, err := schedule.ClashesFor(s.db, id, today, theEndOfTime, today)
		if err == nil && len(clashes) > 0 {
			view, err := s.buildSettings(r, "", "")
			if err != nil {
				fail(w, r, http.StatusInternalServerError, "Couldn't load settings.")
				return
			}
			view.RemovalClashes = clashes
			view.RemovalTarget = id
			view.RemovalName = nameOf(s.db, id)
			renderNamed(w, r, "settings", view, http.StatusOK)
			return
		}
	}

	// Clears forward-looking scheduling only. Past rows stay: they explain
	// history. Time off dated in the past is left alone for the same reason.
	err = s.db.Tx(func(tx *sql.Tx) error {
		return deactivateInstructor(tx, id, today)
	})
	if err != nil {
		redraw("", "Couldn't remove them.", http.StatusInternalServerError)
		return
	}

	booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
		"staff.removed", "Removed from the team", "instructor", id, s.now())
	done := "Removed. Their past lessons still name them."
	if note != "" {
		done = note + " " + done
	}
	redraw(done, "", http.StatusOK)
}

// nameOf is for a confirmation that names the person rather than an id.
func nameOf(db *store.DB, instructorID string) string {
	var name string
	db.QueryRow("SELECT name FROM instructors WHERE id = ?", instructorID).Scan(&name)
	return name
}

// theEndOfTime bounds a search that should have no upper bound.
//
// Removal must strand nothing, so it looks at every confirmed lesson
// still to come rather than a window. A fixed lookahead of a year or two
// is the kind of thing that works until a school imports a season of
// bookings or lengthens its booking window, and then quietly misses the
// far end. Times are stored as sortable wall-clock strings, so this
// compares correctly and costs nothing.
const theEndOfTime = "9999-12-31"

// transferOwnership hands the school to somebody else.
//
// Both role changes happen in one transaction: there is no constraint
// stopping a school having two owners or none, and either would break every
// role check in the app. The person doing it loses their own owner powers
// the moment it lands, and only the new owner can transfer it back.
func (s *Server) transferOwnership(w http.ResponseWriter, r *http.Request, st Staff,
	redraw func(string, string, int)) {

	id := r.FormValue("instructor")
	if id == st.InstructorID {
		redraw("", "You already own this school.", http.StatusBadRequest)
		return
	}

	var name string
	var deactivated sql.NullString
	err := s.db.QueryRow(`SELECT name, deactivated_at FROM instructors
	                      WHERE id = ? AND tenant_id = ?`, id, st.TenantID).Scan(&name, &deactivated)
	if errors.Is(err, sql.ErrNoRows) {
		redraw("", "That person isn't on the team.", http.StatusNotFound)
		return
	}
	if err != nil {
		redraw("", "Couldn't check that person.", http.StatusInternalServerError)
		return
	}
	if deactivated.Valid {
		redraw("", "You can't hand the school to somebody who has been removed.",
			http.StatusBadRequest)
		return
	}

	err = s.db.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE instructors SET role = 'instructor' WHERE id = ?`,
			st.InstructorID); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE instructors SET role = 'owner' WHERE id = ?`, id)
		return err
	})
	if err != nil {
		redraw("", "Couldn't transfer ownership.", http.StatusInternalServerError)
		return
	}

	booking.Log(s.db, st.TenantID, booking.ActorStaff, st.Name,
		"staff.ownership", "Ownership transferred to "+name, "instructor", id, s.now())

	// The page they are on is now one they may not see, so send them
	// somewhere they may. Re-rendering settings would 404 on the next click
	// and read as a bug rather than as the transfer working.
	hx.SeeOther(w, r, "/dashboard")
}

// timezone is the school's zone, for date arithmetic.
func (s *Server) timezone() string {
	_, _, tz, _ := s.tenant()
	return tz
}

// nullIfBlank stores NULL rather than an empty string, so "never asked"
// and "asked and cleared" look the same to every reader of the column.
func nullIfBlank(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// upperFirst starts a validation message with a capital.
//
// The messages are written lower-case where they are raised, because they
// describe the input and travel with the rule that rejected it. On screen
// they are sentences.
func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// deactivateInstructor takes somebody off the team inside a transaction:
// marks the row and clears their forward-looking scheduling. Past rows
// stay, because they explain history. Shared by an owner removing someone
// and by someone deleting their own account from the app.
func deactivateInstructor(tx *sql.Tx, id, today string) error {
	if _, err := tx.Exec(`UPDATE instructors SET deactivated_at = CURRENT_TIMESTAMP
	                      WHERE id = ?`, id); err != nil {
		return err
	}
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM availability_templates WHERE instructor_id = ?`, []any{id}},
		{`DELETE FROM extra_availability WHERE instructor_id = ? AND date >= ?`, []any{id, today}},
		{`DELETE FROM blocked_dates WHERE instructor_id = ? AND date >= ?`, []any{id, today}},
		{`DELETE FROM waitlist_entries WHERE instructor_id = ?`, []any{id}},
	} {
		if _, err := tx.Exec(stmt.sql, stmt.args...); err != nil {
			return err
		}
	}
	return nil
}
