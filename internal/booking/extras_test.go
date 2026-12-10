package booking

import (
	"errors"
	"regexp"
	"testing"

	"github.com/srikrishna180/driving-schools/internal/domain"
)

/* ---------------------------------------------------------- reschedule */

func TestMovingABookingKeepsItsIdentity(t *testing.T) {
	// Moving is not cancel-and-rebook. The booking must keep its id, its
	// price and its Stripe reference: a new id breaks the guest link
	// already in their inbox, and losing the payment reference means a
	// refund has nothing to refund against.
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	cleanup(t, db, "2099-06-0")

	made, err := CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-06-01T09:00", EndTime: "2099-06-01T10:00", Price: 70,
		StripePaymentIntentID: "pi_move_test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	err = Reschedule(db, made.BookingID, "2099-06-02T14:00", "2099-06-02T15:00",
		false, fixedNow, domain.DefaultTimezone, nil)
	if err != nil {
		t.Fatalf("reschedule: %v", err)
	}

	var start, status, intent string
	var price float64
	db.QueryRow(`SELECT start_time, status, price, coalesce(stripe_payment_intent_id,'')
	             FROM bookings WHERE id = ?`, made.BookingID).
		Scan(&start, &status, &price, &intent)

	if start != "2099-06-02T14:00" {
		t.Errorf("start = %q", start)
	}
	if status != "confirmed" {
		t.Errorf("status = %q — moving must not cancel", status)
	}
	if price != 70 {
		t.Errorf("price = %v — moving must not reprice", price)
	}
	if intent != "pi_move_test" {
		t.Error("the payment reference was lost; a refund would have nothing to work against")
	}

	// And no cancellation was recorded, so no fee was charged.
	var cancellations int
	db.QueryRow("SELECT count(*) FROM cancellations WHERE booking_id = ?",
		made.BookingID).Scan(&cancellations)
	if cancellations != 0 {
		t.Error("moving a booking recorded a cancellation, which would charge a fee")
	}
}

func TestMovingIntoATakenSlotIsRefused(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	cleanup(t, db, "2099-07-0")

	a, _ := CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-07-01T09:00", EndTime: "2099-07-01T10:00", Price: 70})
	CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-07-01T11:00", EndTime: "2099-07-01T12:00", Price: 70})

	err := Reschedule(db, a.BookingID, "2099-07-01T11:00", "2099-07-01T12:00",
		true, fixedNow, domain.DefaultTimezone, nil)
	if !errors.Is(err, ErrSlotUnavailable) {
		t.Fatalf("got %v, want ErrSlotUnavailable", err)
	}
}

func TestABookingDoesNotClashWithItself(t *testing.T) {
	// The clash check has to exclude the row being moved, or shortening a
	// booking by fifteen minutes is refused as a double-booking.
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	cleanup(t, db, "2099-08-0")

	made, _ := CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-08-01T09:00", EndTime: "2099-08-01T10:00", Price: 70})

	if err := Reschedule(db, made.BookingID, "2099-08-01T09:15", "2099-08-01T10:15",
		true, fixedNow, domain.DefaultTimezone, nil); err != nil {
		t.Fatalf("overlapping its own old time was refused: %v", err)
	}
}

func TestACustomerMustGiveTheSameNoticeToMoveAsToCancel(t *testing.T) {
	// Otherwise moving a lesson to next year and cancelling it there is a
	// way around the cancellation policy.
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant) // 24 hours' notice
	cleanup(t, db, "2099-02-01")

	// Two hours away: inside the window.
	made, _ := CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-02-01T11:00", EndTime: "2099-02-01T12:00", Price: 70})

	err := Reschedule(db, made.BookingID, "2099-02-20T09:00", "2099-02-20T10:00",
		false, fixedNow, domain.DefaultTimezone, nil)
	if err != ErrTooLateToMove {
		t.Fatalf("a late customer move gave %v, want ErrTooLateToMove", err)
	}

	// Staff move bookings for operational reasons and are not bound by it.
	if err := Reschedule(db, made.BookingID, "2099-02-20T09:00", "2099-02-20T10:00",
		true, fixedNow, domain.DefaultTimezone, nil); err != nil {
		t.Fatalf("staff were refused: %v", err)
	}
}

func TestABookingCannotMoveIntoThePast(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	cleanup(t, db, "2099-09-0")

	made, _ := CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: "2099-09-01T09:00", EndTime: "2099-09-01T10:00", Price: 70})

	if err := Reschedule(db, made.BookingID, "2020-01-01T09:00", "2020-01-01T10:00",
		true, fixedNow, domain.DefaultTimezone, nil); err == nil {
		t.Fatal("a booking was moved into the past")
	}
}

/* ------------------------------------------------------------ waitlist */

func TestSomebodyIsOnlyToldOnce(t *testing.T) {
	// A second cancellation the same day must not email them again. Being
	// told twice about a slot somebody else already took is worse than not
	// being told at all.
	db, tenant, instructor, client := testDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM waitlist_entries WHERE client_id = ?", client) })

	if err := JoinWaitlist(db, tenant, instructor, client, "2099-10-01"); err != nil {
		t.Fatalf("join: %v", err)
	}

	waiting, err := WaitingFor(db, instructor, "2099-10-01")
	if err != nil || len(waiting) != 1 {
		t.Fatalf("waiting = %d, err %v", len(waiting), err)
	}

	if err := MarkNotified(db, waiting[0].ID, fixedNow); err != nil {
		t.Fatalf("mark: %v", err)
	}

	again, _ := WaitingFor(db, instructor, "2099-10-01")
	if len(again) != 0 {
		t.Fatal("somebody already told is still on the list to tell")
	}
}

func TestNotifiedAtIsStoredTheWayTheOtherStackWroteIt(t *testing.T) {
	// Both stacks read this column. An epoch number where an ISO string is
	// expected is a date in 1970 or a parse error, depending which side
	// reads it.
	db, tenant, instructor, client := testDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM waitlist_entries WHERE client_id = ?", client) })

	JoinWaitlist(db, tenant, instructor, client, "2099-10-02")
	waiting, _ := WaitingFor(db, instructor, "2099-10-02")
	MarkNotified(db, waiting[0].ID, fixedNow)

	var notified string
	db.QueryRow("SELECT notified_at FROM waitlist_entries WHERE id = ?",
		waiting[0].ID).Scan(&notified)

	// e.g. "2099-02-01T09:00:00.000Z"
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`).MatchString(notified) {
		t.Fatalf("notified_at = %q, not the ISO 8601 shape the other stack wrote", notified)
	}
}

func TestAskingTwiceIsTheSameAsAskingOnce(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM waitlist_entries WHERE client_id = ?", client) })

	JoinWaitlist(db, tenant, instructor, client, "2099-10-03")
	JoinWaitlist(db, tenant, instructor, client, "2099-10-03")

	waiting, _ := WaitingFor(db, instructor, "2099-10-03")
	if len(waiting) != 1 {
		t.Fatalf("%d entries — a duplicate means two emails", len(waiting))
	}
}

/* -------------------------------------------------------- activity log */

func TestTheLogRecordsWhoDidWhat(t *testing.T) {
	db, tenant, _, _ := testDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM activity_log WHERE action = 'test.action'") })

	Log(db, tenant, ActorStaff, "Priya Raman", "test.action",
		"Did a thing", "booking", "bk1", fixedNow)

	var actorType, actorName, summary, subject, created string
	err := db.QueryRow(`SELECT actor_type, actor_name, summary,
	                    coalesce(subject_id,''), created_at
	                    FROM activity_log WHERE action = 'test.action'`).
		Scan(&actorType, &actorName, &summary, &subject, &created)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}

	if actorType != "staff" || actorName != "Priya Raman" {
		t.Errorf("actor = %s/%s", actorType, actorName)
	}
	if subject != "bk1" {
		t.Errorf("subject = %q", subject)
	}

	// The same shape SQLite's CURRENT_TIMESTAMP writes, and the same shape
	// already in the table — not epoch milliseconds.
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$`).MatchString(created) {
		t.Fatalf("created_at = %q, not the SQL datetime the other rows use", created)
	}
}

func TestLoggingNeverBreaksTheCaller(t *testing.T) {
	// Called after the thing it describes has committed. Losing an audit
	// line is bad; undoing a refund because the audit line failed is worse.
	db, _, _, _ := testDB(t)
	Log(db, "no-such-tenant", ActorSystem, "", "test.bad", "summary", "", "", fixedNow)
	// Reaching here without a panic is the assertion.
}

func TestAnEmptyActorNameBecomesSomethingHonest(t *testing.T) {
	db, tenant, _, _ := testDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM activity_log WHERE action = 'test.anon'") })

	Log(db, tenant, ActorSystem, "", "test.anon", "Something happened", "", "", fixedNow)

	var name string
	db.QueryRow("SELECT actor_name FROM activity_log WHERE action = 'test.anon'").Scan(&name)
	if name != "unknown" {
		t.Fatalf("actor_name = %q, want a placeholder rather than an empty audit line", name)
	}
}

func TestRecentActivityReadsNewestFirst(t *testing.T) {
	db, tenant, _, _ := testDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM activity_log WHERE action LIKE 'test.order%'") })

	Log(db, tenant, ActorStaff, "A", "test.order1", "first", "", "", fixedNow)
	Log(db, tenant, ActorStaff, "B", "test.order2", "second", "", "", fixedNow.Add(60e9))

	got, err := RecentActivity(db, tenant, 50)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, a := range got {
		if a.Action == "test.order2" {
			return // newest first
		}
		if a.Action == "test.order1" {
			t.Fatal("the older entry came first")
		}
	}
}

/* ------------------------------------------------------------ packages */

func TestBuyingAPackageAddsSpendableCredit(t *testing.T) {
	db, tenant, _, client := testDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM account_credits WHERE client_id = ?", client) })

	before, _ := AvailableBalance(db, tenant, client)

	if err := CreditPackage(db, tenant, client, "10 Hour Package",
		"pi_pkg_1", 700, fixedNow); err != nil {
		t.Fatalf("credit: %v", err)
	}

	after, _ := AvailableBalance(db, tenant, client)
	if after != before+700 {
		t.Fatalf("balance %v, want %v", after, before+700)
	}
}

func TestAPackageIsCreditedOncePerPayment(t *testing.T) {
	// Stripe retries. Crediting twice for one payment is money given away,
	// and the customer has no reason to mention it.
	db, tenant, _, client := testDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM account_credits WHERE client_id = ?", client) })

	CreditPackage(db, tenant, client, "10 Hour Package", "pi_pkg_2", 700, fixedNow)
	CreditPackage(db, tenant, client, "10 Hour Package", "pi_pkg_2", 700, fixedNow)

	balance, _ := AvailableBalance(db, tenant, client)
	if balance != 700 {
		t.Fatalf("balance %v after a duplicate webhook, want 700", balance)
	}
}

func TestBoughtCreditIsMarkedAsCash(t *testing.T) {
	// non_cash separates credit somebody paid for from goodwill credit a
	// cancellation produced. A refund has to respect that difference.
	db, tenant, _, client := testDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM account_credits WHERE client_id = ?", client) })

	CreditPackage(db, tenant, client, "1 Hour Voucher", "pi_pkg_3", 70, fixedNow)

	var nonCash int
	db.QueryRow(`SELECT non_cash FROM account_credits
	             WHERE client_id = ? AND note LIKE '%pi_pkg_3%'`, client).Scan(&nonCash)
	if nonCash != 0 {
		t.Fatal("a bought package was marked non-cash; a refund would treat it as goodwill")
	}
}
