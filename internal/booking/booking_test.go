package booking

import (
	"errors"
	"sync"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/testdb"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// Runs against a copy of the real database, so the schema and its
// constraints are the ones production has rather than ones invented here.
func testDB(t *testing.T) (*store.DB, string, string, string) {
	t.Helper()
	path := testdb.Open(t)
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	var tenantID, instructorID, clientID string
	if err := db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID); err != nil {
		t.Fatalf("tenant: %v", err)
	}
	if err := db.QueryRow("SELECT id FROM instructors LIMIT 1").Scan(&instructorID); err != nil {
		t.Fatalf("instructor: %v", err)
	}
	// Its own client, rather than whatever the seed happened to leave
	// behind: a test that depends on seed data fails for the wrong reason
	// the first time somebody rebuilds the database.
	clientID = domain.NewID()
	_, err = db.Exec(
		`INSERT INTO clients (id, tenant_id, user_id, name, email)
		 VALUES (?, ?, NULL, 'Port Test', ?)`,
		clientID, tenantID, clientID+"@test.invalid",
	)
	if err != nil {
		t.Fatalf("create test client: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM clients WHERE id = ?", clientID) })

	return db, tenantID, instructorID, clientID
}

// cleanup removes anything a test wrote, so the shared copy stays usable.
func cleanup(t *testing.T, db *store.DB, slotPrefix string) {
	t.Helper()
	t.Cleanup(func() {
		db.Exec(`DELETE FROM account_credits WHERE source_booking_id IN
			(SELECT id FROM bookings WHERE start_time LIKE ?)`, slotPrefix+"%")
		db.Exec("DELETE FROM bookings WHERE start_time LIKE ?", slotPrefix+"%")
	})
}

func TestCreatesAConfirmedBooking(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	cleanup(t, db, "2099-01-01")

	got, err := CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-01-01T09:00", EndTime: "2099-01-01T10:00", Price: 70,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got.BookingID == "" || len(got.BookingID) != 21 {
		t.Fatalf("booking id %q is not a nanoid", got.BookingID)
	}

	var status string
	var price float64
	err = db.QueryRow("SELECT status, price FROM bookings WHERE id = ?", got.BookingID).
		Scan(&status, &price)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if status != "confirmed" || price != 70 {
		t.Fatalf("status=%s price=%v", status, price)
	}
}

func TestOverlappingBookingIsRefused(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	cleanup(t, db, "2099-01-02")

	base := CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-01-02T09:00", EndTime: "2099-01-02T10:00", Price: 70,
	}
	if _, err := CreateConfirmed(db, base); err != nil {
		t.Fatalf("first booking: %v", err)
	}

	// Starts inside the first. The unique index on (instructor_id,
	// start_time) would not catch this — only the clash check does.
	overlapping := base
	overlapping.StartTime, overlapping.EndTime = "2099-01-02T09:30", "2099-01-02T10:30"
	if _, err := CreateConfirmed(db, overlapping); !errors.Is(err, ErrSlotUnavailable) {
		t.Fatalf("overlap returned %v, want ErrSlotUnavailable", err)
	}
}

func TestBackToBackBookingsAreAllowed(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	cleanup(t, db, "2099-01-03")

	base := CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-01-03T09:00", EndTime: "2099-01-03T10:00", Price: 70,
	}
	if _, err := CreateConfirmed(db, base); err != nil {
		t.Fatalf("first: %v", err)
	}

	// 10:00 starts exactly as the first ends. That is two lessons, not a
	// clash, and refusing it would lose a real booking.
	next := base
	next.StartTime, next.EndTime = "2099-01-03T10:00", "2099-01-03T11:00"
	if _, err := CreateConfirmed(db, next); err != nil {
		t.Fatalf("back-to-back booking refused: %v", err)
	}
}

func TestTwoPeopleBuyingTheSameSlotOnlyOneWins(t *testing.T) {
	// The race this function exists to close. Without BEGIN IMMEDIATE both
	// callers read "free" before either writes, and the customer who turns
	// up second finds somebody else in the car.
	db, tenant, instructor, client := testDB(t)
	cleanup(t, db, "2099-01-04")

	const racers = 8
	params := CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-01-04T09:00", EndTime: "2099-01-04T10:00", Price: 70,
	}

	var wg sync.WaitGroup
	results := make([]error, racers)
	start := make(chan struct{})

	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start // release them together
			_, results[i] = CreateConfirmed(db, params)
		}(i)
	}
	close(start)
	wg.Wait()

	var won, lost int
	for i, err := range results {
		switch {
		case err == nil:
			won++
		case errors.Is(err, ErrSlotUnavailable):
			lost++
		default:
			t.Errorf("racer %d failed unexpectedly: %v", i, err)
		}
	}

	if won != 1 {
		t.Fatalf("%d of %d bookings succeeded; exactly 1 must", won, racers)
	}
	if lost != racers-1 {
		t.Fatalf("%d lost cleanly, want %d", lost, racers-1)
	}

	var rows int
	if err := db.QueryRow(
		"SELECT count(*) FROM bookings WHERE start_time = ?", params.StartTime,
	).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("%d booking rows exist for the slot", rows)
	}
}

func TestCreditIsDebitedOnlyWhenTheBookingExists(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	cleanup(t, db, "2099-01-05")

	// Give them credit to spend, the way a cancellation or a package would.
	if _, err := db.Exec(
		`INSERT INTO account_credits (id, tenant_id, client_id, amount, type, non_cash, note)
		 VALUES (?, ?, ?, 50, 'credit', 0, 'test credit')`,
		domain.NewID(), tenant, client,
	); err != nil {
		t.Fatalf("seed credit: %v", err)
	}

	before, err := AvailableBalance(db, tenant, client)
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if before != 50 {
		t.Fatalf("starting balance %v, want 50", before)
	}

	got, err := CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-01-05T09:00", EndTime: "2099-01-05T10:00",
		Price: 70, CreditApplied: 20,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	after, err := AvailableBalance(db, tenant, client)
	if err != nil {
		t.Fatal(err)
	}
	if want := before - 20; after != want {
		t.Fatalf("balance %v, want %v", after, want)
	}

	// Stored as a negative ledger row, not a mutated balance column.
	var amount float64
	err = db.QueryRow(
		"SELECT amount FROM account_credits WHERE source_booking_id = ?", got.BookingID,
	).Scan(&amount)
	if err != nil {
		t.Fatalf("ledger row: %v", err)
	}
	if amount != -20 {
		t.Fatalf("ledger amount %v, want -20", amount)
	}
}

func TestAFailedBookingSpendsNoCredit(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	cleanup(t, db, "2099-01-06")

	// Credit to spend. This used to be left out, and the booking went
	// through anyway: nothing checked that the balance covered what was
	// being applied, so the test passed by exercising the bug.
	if _, err := db.Exec(`
		INSERT INTO account_credits (id, tenant_id, client_id, amount, type, note)
		VALUES (?, ?, ?, 15, 'credit', 'test float')`,
		domain.NewID(), tenant, client); err != nil {
		t.Fatalf("seeding credit: %v", err)
	}

	params := CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-01-06T09:00", EndTime: "2099-01-06T10:00",
		Price: 70, CreditApplied: 15,
	}
	if _, err := CreateConfirmed(db, params); err != nil {
		t.Fatalf("first: %v", err)
	}

	before, _ := AvailableBalance(db, tenant, client)
	if _, err := CreateConfirmed(db, params); !errors.Is(err, ErrSlotUnavailable) {
		t.Fatalf("second booking should clash, got %v", err)
	}
	after, _ := AvailableBalance(db, tenant, client)

	if after != before {
		t.Fatalf("a refused booking moved the balance from %v to %v", before, after)
	}
}

func TestBookingNeedsAClient(t *testing.T) {
	db, tenant, instructor, _ := testDB(t)
	_, err := CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor,
		StartTime: "2099-01-07T09:00", EndTime: "2099-01-07T10:00", Price: 70,
	})
	if err == nil {
		t.Fatal("a booking with no client should be refused")
	}
}

func TestBalanceNeverGoesNegative(t *testing.T) {
	// A negative balance would be a bug, and showing one to a customer is
	// worse than showing nothing — so the sum is clamped at zero rather
	// than reported faithfully.
	db, tenant, client := func() (*store.DB, string, string) {
		db, tenant, _, client := testDB(t)
		return db, tenant, client
	}()

	if _, err := db.Exec(
		`INSERT INTO account_credits (id, tenant_id, client_id, amount, type, non_cash, note)
		 VALUES (?, ?, ?, -25, 'debit', 1, 'test overdraw')`,
		domain.NewID(), tenant, client,
	); err != nil {
		t.Fatalf("seed debit: %v", err)
	}

	got, err := AvailableBalance(db, tenant, client)
	if err != nil {
		t.Fatal(err)
	}
	if got != 0 {
		t.Fatalf("balance %v, want 0", got)
	}
}
