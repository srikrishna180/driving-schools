// Package catalog is what the school sells: lesson lengths and prepaid
// packages, owned by the database rather than by the Go source.
//
// They used to be literals in config.DriveAcademy. That made adding a
// package a code change, a build and a deploy — for a value the owner is
// the only person who actually knows. Everything else in config genuinely
// is a deployment decision (the cancellation scale is the terms of
// service; the logbook rule is Queensland law). These two were not.
//
// Nothing holds a foreign key to either table. A booking records its own
// minutes and its own price, and a package purchase lands in the credit
// ledger as a note, so deleting from the catalogue changes what is on
// sale tomorrow and nothing about what happened yesterday.
package catalog

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Service is a config.Service with the database's id attached, so the
// owner's edit form knows which row it is changing. Everything that only
// reads the catalogue takes config.Service and is unaware this package
// exists.
type Service struct {
	ID string
	config.Service
}

// Package is the same arrangement for a prepaid bundle.
type Package struct {
	ID string
	config.Package
}

// Load returns the school's catalogue, seeding it from seed the first time
// it is asked for.
//
// The seed matters: this ships to a deployment that already has a live
// catalogue in its binary, and migrating must not empty the shop. A
// migration could not do it — tenant ids are not known when the SQL runs,
// and the values live in Go.
//
// An empty catalogue a second time is a real state, not a prompt to
// re-seed: an owner who deletes every package has switched packages off.
// Seeding is therefore keyed on the tenant never having been seeded, which
// the services table answers — a school always sells at least one lesson.
func Load(db *store.DB, tenantID string, seed config.School) ([]Service, []Package, error) {
	seeded, err := hasServices(db, tenantID)
	if err != nil {
		return nil, nil, err
	}
	if !seeded {
		if err := Seed(db, tenantID, seed); err != nil {
			return nil, nil, err
		}
	}

	services, err := Services(db, tenantID)
	if err != nil {
		return nil, nil, err
	}
	packages, err := Packages(db, tenantID)
	return services, packages, err
}

func hasServices(db *store.DB, tenantID string) (bool, error) {
	var n int
	err := db.QueryRow(
		"SELECT count(*) FROM services WHERE tenant_id = ?", tenantID).Scan(&n)
	return n > 0, err
}

// Seed writes a starting catalogue. Exported for tests and for the
// onboarding action, which needs a new school to have something to sell.
func Seed(db *store.DB, tenantID string, from config.School) error {
	return db.Tx(func(tx *sql.Tx) error {
		for i, svc := range from.Services {
			if _, err := tx.Exec(`
				INSERT INTO services (id, tenant_id, name, minutes, description, price, position)
				VALUES (?, ?, ?, ?, ?, ?, ?)`,
				domain.NewID(), tenantID, svc.Name, svc.Minutes,
				svc.Description, svc.Price, i); err != nil {
				return err
			}
		}
		for i, p := range from.Packages {
			if _, err := tx.Exec(`
				INSERT INTO packages (id, tenant_id, slug, name, price, credit_value,
				                      blurb, includes, note, position)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				domain.NewID(), tenantID, p.Slug, p.Name, p.Price, p.CreditValue,
				p.Blurb, strings.Join(p.Includes, "\n"), p.Note, i); err != nil {
				return err
			}
		}
		return nil
	})
}

// Services lists lesson lengths in the order the owner arranged them.
func Services(db *store.DB, tenantID string) ([]Service, error) {
	rows, err := db.Query(`
		SELECT id, name, minutes, description, price
		FROM services WHERE tenant_id = ?
		ORDER BY position, minutes`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Service
	for rows.Next() {
		var s Service
		if err := rows.Scan(&s.ID, &s.Name, &s.Minutes,
			&s.Description, &s.Price); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Packages lists prepaid bundles in the owner's order.
func Packages(db *store.DB, tenantID string) ([]Package, error) {
	rows, err := db.Query(`
		SELECT id, slug, name, price, credit_value, blurb, includes, note
		FROM packages WHERE tenant_id = ?
		ORDER BY position, price`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Package
	for rows.Next() {
		var p Package
		var includes string
		if err := rows.Scan(&p.ID, &p.Slug, &p.Name, &p.Price,
			&p.CreditValue, &p.Blurb, &includes, &p.Note); err != nil {
			return nil, err
		}
		p.Includes = splitLines(includes)
		out = append(out, p)
	}
	return out, rows.Err()
}

// splitLines turns the stored bullet block back into a list, dropping
// blanks so a stray newline in the textarea is not an empty bullet.
func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// Plain strips the ids, for the many callers that only want to know what
// is on sale.
func Plain(services []Service) []config.Service {
	out := make([]config.Service, 0, len(services))
	for _, s := range services {
		out = append(out, s.Service)
	}
	return out
}

// PlainPackages is Plain for bundles.
func PlainPackages(packages []Package) []config.Package {
	out := make([]config.Package, 0, len(packages))
	for _, p := range packages {
		out = append(out, p.Package)
	}
	return out
}

// Validation is deliberately here rather than in the web layer: a rule
// about what a lesson may be travels with the thing it describes, and a
// future API inherits it.

// ErrNotFound is returned when an id names no row of this school's. It is
// never "forbidden" — another school's id must not be distinguishable from
// one that does not exist.
var ErrNotFound = errors.New("catalog: no such item")

// SaveService creates a lesson length, or updates one when id is set.
func SaveService(db *store.DB, tenantID, id string, in config.Service) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)

	if in.Name == "" {
		return errors.New("Give the lesson a name.")
	}
	if in.Minutes < 15 || in.Minutes > 480 {
		return errors.New("A lesson runs between 15 minutes and 8 hours.")
	}
	if in.Minutes%5 != 0 {
		// Start times are offered on a grid; an off-grid length makes the
		// calendar's arithmetic produce times nobody would write down.
		return errors.New("Use a length in whole five-minute steps.")
	}
	if in.Price < 0 {
		return errors.New("A price cannot be negative.")
	}

	if id == "" {
		var next int
		db.QueryRow(`SELECT coalesce(max(position), -1) + 1 FROM services
		             WHERE tenant_id = ?`, tenantID).Scan(&next)
		_, err := db.Exec(`
			INSERT INTO services (id, tenant_id, name, minutes, description, price, position)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			domain.NewID(), tenantID, in.Name, in.Minutes,
			in.Description, in.Price, next)
		return err
	}

	res, err := db.Exec(`
		UPDATE services SET name = ?, minutes = ?, description = ?, price = ?
		WHERE id = ? AND tenant_id = ?`,
		in.Name, in.Minutes, in.Description, in.Price, id, tenantID)
	if err != nil {
		return err
	}
	return mustHaveTouchedARow(res)
}

// DeleteService removes a lesson length. The last one may not go: a school
// with nothing to sell has a booking page that cannot be used, and the
// owner would have no way back to this form's "add" path being useful.
func DeleteService(db *store.DB, tenantID, id string) error {
	var n int
	if err := db.QueryRow(
		"SELECT count(*) FROM services WHERE tenant_id = ?", tenantID).Scan(&n); err != nil {
		return err
	}
	if n <= 1 {
		return errors.New("Keep at least one lesson length — the booking page needs something to offer.")
	}

	res, err := db.Exec("DELETE FROM services WHERE id = ? AND tenant_id = ?", id, tenantID)
	if err != nil {
		return err
	}
	return mustHaveTouchedARow(res)
}

// SavePackage creates or updates a prepaid bundle.
func SavePackage(db *store.DB, tenantID, id string, in config.Package, includes []string) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Slug = slugify(in.Slug, in.Name)
	in.Blurb = strings.TrimSpace(in.Blurb)
	in.Note = strings.TrimSpace(in.Note)

	if in.Name == "" {
		return errors.New("Give the package a name.")
	}
	if in.Slug == "" {
		return errors.New("Give the package a web address.")
	}
	if in.Price <= 0 {
		return errors.New("A package has to cost something.")
	}
	if in.CreditValue < in.Price {
		// Credit below price is a package that charges for the privilege
		// of prepaying. Almost certainly a typo, and the saving the page
		// advertises would be negative.
		return errors.New("Credit cannot be less than the price — that would charge extra for paying up front.")
	}

	// One form field per bullet, so the order is the order they appear in
	// and a blank one is a line the owner emptied rather than deleted.
	var lines []string
	for _, line := range includes {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	body := strings.Join(lines, "\n")

	if id == "" {
		var next int
		db.QueryRow(`SELECT coalesce(max(position), -1) + 1 FROM packages
		             WHERE tenant_id = ?`, tenantID).Scan(&next)
		_, err := db.Exec(`
			INSERT INTO packages (id, tenant_id, slug, name, price, credit_value,
			                      blurb, includes, note, position)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			domain.NewID(), tenantID, in.Slug, in.Name, in.Price, in.CreditValue,
			in.Blurb, body, in.Note, next)
		return slugError(err)
	}

	res, err := db.Exec(`
		UPDATE packages SET slug = ?, name = ?, price = ?, credit_value = ?,
		                    blurb = ?, includes = ?, note = ?
		WHERE id = ? AND tenant_id = ?`,
		in.Slug, in.Name, in.Price, in.CreditValue, in.Blurb, body, in.Note,
		id, tenantID)
	if err != nil {
		return slugError(err)
	}
	return mustHaveTouchedARow(res)
}

// DeletePackage removes a bundle. Unlike a lesson length there is no floor:
// deleting the last one switches packages off, which is a supported state —
// the catalogue page and every link to it disappear.
func DeletePackage(db *store.DB, tenantID, id string) error {
	res, err := db.Exec("DELETE FROM packages WHERE id = ? AND tenant_id = ?", id, tenantID)
	if err != nil {
		return err
	}
	return mustHaveTouchedARow(res)
}

// SetOrder writes the owner's arrangement.
//
// The whole list arrives at once, which is what a drag gives you, and the
// positions are rewritten from scratch. Taking a single "moved from here
// to there" instead would mean trusting the browser's idea of where
// everything else was.
//
// Ids that are not this school's are ignored rather than refused: a stale
// tab can post a list containing something since deleted, and rejecting
// the lot would lose the owner's whole arrangement over one dead row. Any
// row the list leaves out keeps its place after the ones named.
func SetOrder(db *store.DB, table, tenantID string, ids []string) error {
	if table != "services" && table != "packages" {
		return errors.New("catalog: unknown table")
	}

	mine, err := idsFor(db, table, tenantID)
	if err != nil {
		return err
	}

	seen := map[string]bool{}
	var order []string
	for _, id := range ids {
		if mine[id] && !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	for _, id := range sortedKeys(mine) {
		if !seen[id] {
			order = append(order, id)
		}
	}

	return db.Tx(func(tx *sql.Tx) error {
		for i, id := range order {
			if _, err := tx.Exec(fmt.Sprintf(
				`UPDATE %s SET position = ? WHERE id = ? AND tenant_id = ?`, table),
				i, id, tenantID); err != nil {
				return err
			}
		}
		return nil
	})
}

func idsFor(db *store.DB, table, tenantID string) (map[string]bool, error) {
	rows, err := db.Query(fmt.Sprintf(
		`SELECT id FROM %s WHERE tenant_id = ? ORDER BY position, rowid`, table), tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out[v] = true
	}
	return out, rows.Err()
}

// sortedKeys keeps the leftover order deterministic, so two rows the drag
// did not mention do not swap places on every save.
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// mustHaveTouchedARow turns "that id is not yours" into "no such item", so
// the answer cannot be used to find out which ids exist elsewhere.
func mustHaveTouchedARow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// slugError turns SQLite's constraint text into something an owner can
// act on. Matched on the columns rather than the index name: the driver
// reports "packages.tenant_id, packages.slug", not the index.
func slugError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.Contains(msg, "UNIQUE constraint failed") && strings.Contains(msg, "packages.slug") {
		return errors.New("Another package already uses that web address.")
	}
	return err
}

// slugify falls back to the name when the owner leaves the address blank,
// which is what they want almost every time.
func slugify(slug, name string) string {
	s := strings.ToLower(strings.TrimSpace(slug))
	if s == "" {
		s = strings.ToLower(strings.TrimSpace(name))
	}
	var b strings.Builder
	dash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}
