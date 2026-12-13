package booking

import (
	"sync"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

// Credit is spendable money. The balance is read when the confirm page
// is built and the debit is written when the booking commits, and
// nothing in between stops a second request spending the same balance.
//
// Two slots booked at the same moment do not clash with each other, so
// the clash check — the only thing inside that transaction — lets both
// through.
func TestTheSameCreditCannotBeSpentTwiceAtOnce(t *testing.T) {
	db, tenantID, instructorID, clientID := testDB(t)
	defer cleanup(t, db, "2098-03-")

	const balance = 70.0
	if _, err := db.Exec(`
		INSERT INTO account_credits (id, tenant_id, client_id, amount, type, note)
		VALUES (?, ?, ?, ?, 'credit', 'test float')`,
		domain.NewID(), tenantID, clientID, balance); err != nil {
		t.Fatalf("seeding credit: %v", err)
	}

	// Two different slots, so they cannot clash: the only guard inside
	// the transaction is the clash check, and it has nothing to say here.
	slots := [][2]string{
		{"2098-03-02T09:00", "2098-03-02T10:00"},
		{"2098-03-02T11:00", "2098-03-02T12:00"},
	}

	var wg sync.WaitGroup
	results := make([]error, len(slots))
	start := make(chan struct{})
	for i, slot := range slots {
		wg.Add(1)
		go func(i int, slot [2]string) {
			defer wg.Done()
			<-start
			_, results[i] = CreateConfirmed(db, CreateParams{
				TenantID:      tenantID,
				InstructorID:  instructorID,
				ClientID:      clientID,
				StartTime:     slot[0],
				EndTime:       slot[1],
				Price:         balance,
				CreditApplied: balance, // each spends the whole balance
			})
		}(i, slot)
	}
	close(start)
	wg.Wait()

	var succeeded int
	for i, err := range results {
		if err == nil {
			succeeded++
		} else {
			t.Logf("slot %d refused: %v", i, err)
		}
	}

	// The ledger is the truth. AvailableBalance clamps at zero, which
	// would hide an overspend, so sum it raw.
	var raw float64
	db.QueryRow(`SELECT coalesce(sum(amount), 0) FROM account_credits
	             WHERE tenant_id = ? AND client_id = ?`, tenantID, clientID).Scan(&raw)

	if raw < 0 {
		t.Errorf("the ledger is %v: $%v of credit paid for $%v of lessons. "+
			"%d of %d bookings committed",
			raw, balance, balance*float64(succeeded), succeeded, len(slots))
	}
	if shown, _ := AvailableBalance(db, tenantID, clientID); shown != 0 && raw < 0 {
		t.Errorf("balance shows %v while the ledger is %v", shown, raw)
	}
}

// The same hole without any concurrency: spend the balance, then spend
// it again. If nothing checks the balance at the point of debit, the
// second booking is simply free.
func TestCreditCannotBeSpentTwiceInSequence(t *testing.T) {
	db, tenantID, instructorID, clientID := testDB(t)
	defer cleanup(t, db, "2098-04-")

	const balance = 70.0
	if _, err := db.Exec(`
		INSERT INTO account_credits (id, tenant_id, client_id, amount, type, note)
		VALUES (?, ?, ?, ?, 'credit', 'test float')`,
		domain.NewID(), tenantID, clientID, balance); err != nil {
		t.Fatalf("seeding credit: %v", err)
	}

	for i, slot := range [][2]string{
		{"2098-04-02T09:00", "2098-04-02T10:00"},
		{"2098-04-02T11:00", "2098-04-02T12:00"},
	} {
		_, err := CreateConfirmed(db, CreateParams{
			TenantID: tenantID, InstructorID: instructorID, ClientID: clientID,
			StartTime: slot[0], EndTime: slot[1],
			Price: balance, CreditApplied: balance,
		})
		t.Logf("booking %d: err=%v", i+1, err)
	}

	var raw float64
	db.QueryRow(`SELECT coalesce(sum(amount), 0) FROM account_credits
	             WHERE tenant_id = ? AND client_id = ?`, tenantID, clientID).Scan(&raw)
	if raw < 0 {
		t.Errorf("ledger is %v after spending $%v twice from a $%v balance",
			raw, balance, balance)
	}
}

// Spending more than the balance in a single booking is the same bug
// with one request instead of two.
func TestABookingCannotSpendMoreCreditThanExists(t *testing.T) {
	db, tenantID, instructorID, clientID := testDB(t)
	defer cleanup(t, db, "2098-05-")

	if _, err := db.Exec(`
		INSERT INTO account_credits (id, tenant_id, client_id, amount, type, note)
		VALUES (?, ?, ?, 10, 'credit', 'small float')`,
		domain.NewID(), tenantID, clientID); err != nil {
		t.Fatalf("seeding credit: %v", err)
	}

	_, err := CreateConfirmed(db, CreateParams{
		TenantID: tenantID, InstructorID: instructorID, ClientID: clientID,
		StartTime: "2098-05-02T09:00", EndTime: "2098-05-02T10:00",
		Price: 500, CreditApplied: 500,
	})
	t.Logf("err=%v", err)

	var raw float64
	db.QueryRow(`SELECT coalesce(sum(amount), 0) FROM account_credits
	             WHERE tenant_id = ? AND client_id = ?`, tenantID, clientID).Scan(&raw)
	if raw < 0 {
		t.Errorf("ledger is %v: spent $500 of a $10 balance", raw)
	}
}
