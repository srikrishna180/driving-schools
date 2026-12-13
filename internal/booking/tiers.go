package booking

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Tier is a stored rule, which is a domain.FeeTier that knows its own row.
type Tier struct {
	ID string
	domain.FeeTier
}

// ErrNoTier is a threshold that is not there to edit or remove.
var ErrNoTier = errors.New("booking: no such cancellation tier")

// LoadTiers reads a school's scale, seeding it from the configured one the
// first time.
//
// Seeding on read rather than in a migration keeps the two in step for a
// deployment that upgrades without anybody opening the settings page: the
// first cancellation after the upgrade is charged the same as the last one
// before it.
//
// Whether it has happened is recorded on the tenant, not inferred from an
// empty table. An owner who deletes every rule is stating a policy, and
// reading emptiness as "not seeded yet" put the factory scale back on the
// next page load.
func LoadTiers(db *store.DB, tenantID string, seed []domain.FeeTier) ([]Tier, error) {
	var seeded int
	if err := db.QueryRow(
		`SELECT cancellation_tiers_seeded FROM tenants WHERE id = ?`, tenantID,
	).Scan(&seeded); err != nil {
		return nil, err
	}
	if seeded == 1 {
		// Already done once. Whatever is there now is the school's own
		// scale, including none at all.
		return Tiers(db, tenantID)
	}

	if len(seed) > 0 {
		if err := SeedTiers(db, tenantID, seed); err != nil {
			return nil, err
		}
	}
	if _, err := db.Exec(
		`UPDATE tenants SET cancellation_tiers_seeded = 1 WHERE id = ?`, tenantID,
	); err != nil {
		return nil, err
	}
	return Tiers(db, tenantID)
}

// Tiers reads the scale without seeding it.
func Tiers(db *store.DB, tenantID string) ([]Tier, error) {
	rows, err := db.Query(`
		SELECT id, within_hours, fee_type, fee_value
		FROM cancellation_tiers WHERE tenant_id = ?
		ORDER BY within_hours`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Tier
	for rows.Next() {
		var t Tier
		var feeType string
		if err := rows.Scan(&t.ID, &t.WithinHours, &feeType, &t.FeeValue); err != nil {
			return nil, err
		}
		t.FeeType = domain.FeeType(feeType)
		out = append(out, t)
	}
	return out, rows.Err()
}

// SeedTiers writes the configured scale as this school's starting point.
func SeedTiers(db *store.DB, tenantID string, from []domain.FeeTier) error {
	for _, t := range from {
		_, err := db.Exec(`
			INSERT OR IGNORE INTO cancellation_tiers
			       (id, tenant_id, within_hours, fee_type, fee_value)
			VALUES (?, ?, ?, ?, ?)`,
			domain.NewID(), tenantID, t.WithinHours, string(t.FeeType), t.FeeValue)
		if err != nil {
			return err
		}
	}
	return nil
}

// Plain drops the row ids, for the maths and the pages that only care
// what the scale says.
//
// Innermost first, which is the order the fee calculation expects: the
// tightest window has to be tested before the looser ones or every late
// cancellation matches the gentlest rule.
func Plain(tiers []Tier) []domain.FeeTier {
	out := make([]domain.FeeTier, 0, len(tiers))
	for _, t := range tiers {
		out = append(out, t.FeeTier)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].WithinHours < out[j].WithinHours })
	return out
}

// SaveTier adds a threshold or edits one. An empty id adds.
func SaveTier(db *store.DB, tenantID, id string, in domain.FeeTier) error {
	if in.WithinHours <= 0 {
		return fmt.Errorf("a notice window has to be more than zero hours")
	}
	if in.WithinHours > 24*90 {
		return fmt.Errorf("that notice window is longer than three months")
	}
	if in.FeeType != domain.FeePercent && in.FeeType != domain.FeeFlat {
		return fmt.Errorf("a fee is either a percentage or an amount")
	}
	if in.FeeValue < 0 {
		return fmt.Errorf("a fee cannot be negative")
	}
	if in.FeeType == domain.FeePercent && in.FeeValue > 100 {
		return fmt.Errorf("a percentage fee cannot be more than 100%%")
	}

	if id == "" {
		_, err := db.Exec(`
			INSERT INTO cancellation_tiers
			       (id, tenant_id, within_hours, fee_type, fee_value)
			VALUES (?, ?, ?, ?, ?)`,
			domain.NewID(), tenantID, in.WithinHours, string(in.FeeType), in.FeeValue)
		return duplicateHours(err)
	}

	res, err := db.Exec(`
		UPDATE cancellation_tiers
		   SET within_hours = ?, fee_type = ?, fee_value = ?
		 WHERE id = ? AND tenant_id = ?`,
		in.WithinHours, string(in.FeeType), in.FeeValue, id, tenantID)
	if err != nil {
		return duplicateHours(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoTier
	}
	return nil
}

// DeleteTier removes a threshold. Removing the last one is allowed: a
// school that charges nothing for a late cancellation is a real policy,
// and the pages say so rather than showing an empty table.
func DeleteTier(db *store.DB, tenantID, id string) error {
	res, err := db.Exec(
		"DELETE FROM cancellation_tiers WHERE id = ? AND tenant_id = ?", id, tenantID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoTier
	}
	return nil
}

// duplicateHours turns the index violation into something an owner can act
// on. The driver names the columns, not the index.
func duplicateHours(err error) error {
	if err == nil {
		return nil
	}
	if s := err.Error(); strings.Contains(s, "UNIQUE constraint failed") &&
		strings.Contains(s, "within_hours") {
		return fmt.Errorf("there is already a rule for that many hours")
	}
	return err
}
