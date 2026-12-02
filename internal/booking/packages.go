package booking

import (
	"fmt"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Buying a prepaid bundle.
//
// There is no packages table and there does not need to be one. A purchase
// is a credit in the existing ledger — the same ledger a cancellation
// credits and checkout spends. One mechanism means a balance is always a
// plain SUM, and a bundle cannot drift out of step with a refund.

// CreditPackage records a bundle purchase as credit.
//
// Idempotent on the payment intent: Stripe retries, and crediting somebody
// twice for one payment is money given away. The check is cheap and the
// alternative is a reconciliation call.
func CreditPackage(db *store.DB, tenantID, clientID, packageName, intentID string,
	creditValue float64, now time.Time) error {

	if intentID != "" {
		var existing int
		err := db.QueryRow(
			"SELECT count(*) FROM account_credits WHERE note LIKE ?",
			"%"+intentID+"%").Scan(&existing)
		if err != nil {
			return err
		}
		if existing > 0 {
			return nil
		}
	}

	note := fmt.Sprintf("Bought %s", packageName)
	if intentID != "" {
		// The payment reference lives in the note so a purchase can be
		// traced back without another table.
		note = fmt.Sprintf("Bought %s (%s)", packageName, intentID)
	}

	_, err := db.Exec(`
		INSERT INTO account_credits (
			id, tenant_id, client_id, amount, type, non_cash, note
		) VALUES (?, ?, ?, ?, 'credit', 0, ?)`,
		domain.NewID(), tenantID, clientID, creditValue, note)
	if err != nil {
		return err
	}

	// non_cash is 0 deliberately: this credit was bought with real money,
	// unlike a goodwill credit from a cancellation. That distinction is
	// what a refund has to respect.
	Log(db, tenantID, ActorCustomer, packageName, "package.purchased",
		fmt.Sprintf("Bought %s — %s credit added", packageName, money(creditValue)),
		"client", clientID, now)

	return nil
}

func money(v float64) string { return fmt.Sprintf("$%.2f", v) }

// round2 keeps money arithmetic to cents. Subtracting floats leaves values
// like 34.999999999999996, and showing a customer a balance of that is how
// a support call starts.
func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }
