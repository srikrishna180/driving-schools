package web

import (
	"net/http"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/hx"
)

type clientRow struct {
	ID      string
	Name    string
	Email   string
	Phone   string
	Address string
	// Guest is a client with nobody signed in behind them — someone who
	// booked once without making an account.
	Guest    bool
	Bookings int
	Credit   float64
}

type clientsView struct {
	Title      string
	SchoolName string
	Staff      Staff
	Nav        string
	Query      string
	Rows       []clientRow
}

// handleClients lists the people who book.
//
// Owner-only. An instructor has no business with the whole customer list:
// it carries contact details and spending for people they never teach.
// Scoping it to "clients I have taught" was considered and rejected —
// that is what the bookings list already shows.
func (s *Server) handleClients(w http.ResponseWriter, r *http.Request) {
	st := staffFrom(r)
	_, schoolName, _, _ := s.tenant()
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	rows, err := s.listClients(st.TenantID, q)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Couldn't load the client list.")
		return
	}

	view := clientsView{
		Title:      "Clients",
		SchoolName: schoolName,
		Staff:      st,
		Nav:        "clients",
		Query:      q,
		Rows:       rows,
	}

	if hx.IsPartial(r) && hx.Target(r) == "client-list" {
		renderNamed(w, r, "client-list", view, http.StatusOK)
		return
	}
	s.renderApp(w, r, "clients", view, "clients")
}

// listClients searches server-side from ?q=, so the result is linkable and
// the whole list is never shipped to the browser.
func (s *Server) listClients(tenantID, q string) ([]clientRow, error) {
	query := `
		SELECT c.id, c.name, c.email, coalesce(c.phone, ''), coalesce(c.address, ''),
		       c.user_id IS NULL,
		       (SELECT count(*) FROM bookings b WHERE b.client_id = c.id),
		       coalesce((SELECT sum(amount) FROM account_credits a WHERE a.client_id = c.id), 0)
		FROM clients c
		WHERE c.tenant_id = ?`
	args := []any{tenantID}

	if q != "" {
		// Guests are ordinary client rows, so they are searchable by the
		// same name, email and phone as everyone else.
		term := "%" + escapeLike(strings.ToLower(q)) + "%"
		query += ` AND (lower(c.name) LIKE ? ESCAPE '\'
		            OR lower(c.email) LIKE ? ESCAPE '\'
		            OR lower(coalesce(c.phone, '')) LIKE ? ESCAPE '\')`
		args = append(args, term, term, term)
	}
	query += " ORDER BY c.name LIMIT 200"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []clientRow
	for rows.Next() {
		var c clientRow
		if err := rows.Scan(&c.ID, &c.Name, &c.Email, &c.Phone, &c.Address,
			&c.Guest, &c.Bookings, &c.Credit); err != nil {
			return nil, err
		}
		// A negative ledger sum would be a bug; showing one to staff is
		// worse than showing nothing.
		if c.Credit < 0 {
			c.Credit = 0
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
