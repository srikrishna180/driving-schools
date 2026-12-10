package guest

import (
	"errors"
	"strings"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/testdb"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

const secret = "test-secret"

func testDB(t *testing.T) (*store.DB, string, string) {
	t.Helper()
	path := testdb.Open(t)
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	var tenantID, instructorID string
	db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)
	db.QueryRow("SELECT id FROM instructors LIMIT 1").Scan(&instructorID)
	return db, tenantID, instructorID
}

func TestTheTokenMatchesTheTypeScriptImplementation(t *testing.T) {
	// Guest links are already sitting in customers' inboxes. A different
	// token means every one of them 404s after the deploy — and those are
	// the only way a guest can reach their own booking.
	//
	// From: createHmac("sha256", secret).update(`guest-booking:${id}`).digest("base64url")
	const fromTypeScript = "Wjx0_6WK-l48vMZehiRsOSrgwpyk2GMa3gXoGS1887s"

	if got := SignToken(secret, "bk123"); got != fromTypeScript {
		t.Fatalf("token = %q, want %q", got, fromTypeScript)
	}
}

func TestATokenIsBoundToOneBooking(t *testing.T) {
	// Otherwise the link to your own booking is a link to everyone's.
	a := SignToken(secret, "bk-a")
	if TokenValid(secret, "bk-b", a) {
		t.Fatal("one booking's token opened another's")
	}
	if !TokenValid(secret, "bk-a", a) {
		t.Fatal("a booking's own token failed")
	}
	if TokenValid("another-secret", "bk-a", a) {
		t.Fatal("a token signed with another secret verified")
	}
}

func TestResolveRefusesWithoutAValidToken(t *testing.T) {
	db, _, _ := testDB(t)
	for _, token := range []string{"", "nonsense", SignToken(secret, "different-booking")} {
		if _, err := Resolve(db, secret, "bk123", token); !errors.Is(err, ErrNotFound) {
			t.Errorf("token %q gave %v, want ErrNotFound", token, err)
		}
	}
}

func TestAGuestCanOpenTheirOwnBooking(t *testing.T) {
	db, tenantID, instructorID := testDB(t)

	// A guest client: nobody signed in behind them.
	clientID, err := FindOrCreateClient(db, tenantID, Details{
		Name: "Jordan Reilly", Email: "guest-test@example.invalid", Phone: "0400000000",
	})
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM clients WHERE id = ?", clientID) })

	made, err := booking.CreateConfirmed(db, booking.CreateParams{
		TenantID: tenantID, InstructorID: instructorID, ClientID: clientID,
		StartTime: "2096-01-02T09:00", EndTime: "2096-01-02T10:00", Price: 70,
	})
	if err != nil {
		t.Fatalf("booking: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM bookings WHERE id = ?", made.BookingID) })

	got, err := Resolve(db, secret, made.BookingID, SignToken(secret, made.BookingID))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got.ClientName != "Jordan Reilly" || got.Price != 70 {
		t.Fatalf("resolved %+v", got)
	}
}

func TestASignedLinkIsNotAWayIntoARegisteredAccount(t *testing.T) {
	// The important one. A guest link must resolve ONLY a booking whose
	// client has nobody behind them. Honouring it once that person has an
	// account makes an old email a permanent, weaker second key to a real
	// account.
	db, tenantID, instructorID := testDB(t)

	var userID string
	if err := db.QueryRow("SELECT id FROM user LIMIT 1").Scan(&userID); err != nil {
		t.Skipf("no user: %v", err)
	}

	clientID := domain.NewID()
	if _, err := db.Exec(`
		INSERT INTO clients (id, tenant_id, user_id, name, email)
		VALUES (?, ?, ?, 'Registered Person', 'registered-test@example.invalid')`,
		clientID, tenantID, userID); err != nil {
		t.Fatalf("client: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM clients WHERE id = ?", clientID) })

	made, err := booking.CreateConfirmed(db, booking.CreateParams{
		TenantID: tenantID, InstructorID: instructorID, ClientID: clientID,
		StartTime: "2096-01-03T09:00", EndTime: "2096-01-03T10:00", Price: 70,
	})
	if err != nil {
		t.Fatalf("booking: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM bookings WHERE id = ?", made.BookingID) })

	// A perfectly valid signature — and it must still be refused.
	_, err = Resolve(db, secret, made.BookingID, SignToken(secret, made.BookingID))
	if !errors.Is(err, ErrNotFound) {
		t.Fatal("a signed link opened a registered customer's booking")
	}
}

func TestAGuestRowIsNeverMatchedToARegisteredCustomersEmail(t *testing.T) {
	// Matching on email alone would let anyone who knows a customer's
	// address book against that customer's account — and read their history
	// through it.
	db, tenantID, _ := testDB(t)

	var userID string
	if err := db.QueryRow("SELECT id FROM user LIMIT 1").Scan(&userID); err != nil {
		t.Skipf("no user: %v", err)
	}

	const shared = "shared-address-test@example.invalid"
	registered := domain.NewID()
	if _, err := db.Exec(`
		INSERT INTO clients (id, tenant_id, user_id, name, email)
		VALUES (?, ?, ?, 'Registered', ?)`, registered, tenantID, userID, shared); err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM clients WHERE id = ?", registered) })

	guestID, err := FindOrCreateClient(db, tenantID, Details{
		Name: "Someone Else", Email: shared, Phone: "0400000000",
	})
	if err != nil {
		t.Fatalf("guest: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM clients WHERE id = ?", guestID) })

	if guestID == registered {
		t.Fatal("a guest was matched onto a registered customer's row")
	}
}

func TestARepeatGuestReusesTheirRow(t *testing.T) {
	db, tenantID, _ := testDB(t)

	const email = "repeat-guest-test@example.invalid"
	first, err := FindOrCreateClient(db, tenantID, Details{
		Name: "Jordan Reilly", Email: email, Phone: "0400000000"})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM clients WHERE id = ?", first) })

	// Same person, new number.
	second, err := FindOrCreateClient(db, tenantID, Details{
		Name: "Jordan Reilly", Email: email, Phone: "0411111111"})
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first != second {
		t.Fatal("a repeat guest got a second client row")
	}

	var phone string
	db.QueryRow("SELECT phone FROM clients WHERE id = ?", first).Scan(&phone)
	if phone != "0411111111" {
		t.Errorf("phone = %q, want the latest", phone)
	}
}

func TestDetailsValidationCatchesTyposWithoutPolicingPeople(t *testing.T) {
	bad := []struct{ name, email, phone, want string }{
		{"", "a@b.co", "0400000000", "name"},
		{"J", "a@b.co", "0400000000", "name"},
		{"Jordan", "not-an-email", "0400000000", "email"},
		{"Jordan", "a@b", "0400000000", "email"},
		{"Jordan", "a@b.co", "123", "phone"},
		{"Jordan", "a@b.co", "", "phone"},
	}
	for _, c := range bad {
		_, err := ParseDetails(c.name, c.email, c.phone, "")
		if err == nil {
			t.Errorf("%+v was accepted", c)
			continue
		}
		if !strings.Contains(strings.ToLower(err.Error()), c.want) {
			t.Errorf("%+v gave an unhelpful message: %v", c, err)
		}
	}

	// And real-world shapes must pass: international numbers, spaces,
	// plus-addressing. Over-strict validation here rejects real customers.
	for _, c := range []struct{ name, email, phone string }{
		{"Jordan Reilly", "jordan@example.com", "0400 000 000"},
		{"Siobhán O'Brien", "siobhan+booking@example.co.uk", "+61 400 000 000"},
		{"Li Wei", "li.wei@sub.domain.example", "(07) 3000 0000"},
	} {
		if _, err := ParseDetails(c.name, c.email, c.phone, ""); err != nil {
			t.Errorf("%+v was rejected: %v", c, err)
		}
	}
}

func TestDetailsAreNormalised(t *testing.T) {
	d, err := ParseDetails("  Jordan Reilly ", "  JORDAN@Example.COM ", " 0400 000 000 ", " 12 Example St ")
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "Jordan Reilly" {
		t.Errorf("name = %q", d.Name)
	}
	// Lowercased so the guest-row lookup matches regardless of how they
	// typed it this time.
	if d.Email != "jordan@example.com" {
		t.Errorf("email = %q", d.Email)
	}
	if d.Address != "12 Example St" {
		t.Errorf("address = %q", d.Address)
	}
}
