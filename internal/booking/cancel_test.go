package booking

import (
	"errors"
	"testing"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// A policy with teeth, so fee maths is actually exercised.
func seedPolicy(t *testing.T, db *store.DB, tenantID string) {
	t.Helper()
	db.Exec("DELETE FROM cancellation_policy WHERE tenant_id = ?", tenantID)
	_, err := db.Exec(`
		INSERT INTO cancellation_policy (
			id, tenant_id, notice_hours, fee_type, fee_value,
			no_show_fee_type, no_show_fee_value,
			instructor_cancel_refund_percent, version
		) VALUES (?, ?, 24, 'percent', 50, 'flat', 35, 100, 3)`,
		domain.NewID(), tenantID,
	)
	if err != nil {
		t.Fatalf("seed policy: %v", err)
	}
	t.Cleanup(func() {
		db.Exec("DELETE FROM cancellation_policy WHERE tenant_id = ?", tenantID)
	})
}

// book creates a confirmed booking at a far-future slot and cleans it up.
func book(t *testing.T, db *store.DB, tenant, instructor, client, start, end string, price float64) string {
	t.Helper()
	got, err := CreateConfirmed(db, CreateParams{
		TenantID: tenant, InstructorID: instructor, ClientID: client,
		StartTime: start, EndTime: end, Price: price,
	})
	if err != nil {
		t.Fatalf("create booking: %v", err)
	}
	t.Cleanup(func() {
		db.Exec("DELETE FROM account_credits WHERE source_booking_id = ?", got.BookingID)
		db.Exec("DELETE FROM cancellations WHERE booking_id = ?", got.BookingID)
		db.Exec("DELETE FROM bookings WHERE id = ?", got.BookingID)
	})
	return got.BookingID
}

// "now" is fixed so notice windows are arithmetic, not wall-clock luck.
var fixedNow = domain.ToInstant("2099-02-01T09:00", domain.DefaultTimezone)

func TestCustomerCancellingEarlyIsCreditedInFull(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	// A week out, well outside the 24 hour window.
	id := book(t, db, tenant, instructor, client, "2099-02-08T09:00", "2099-02-08T10:00", 70)

	out, err := CancelAsClient(db, id, fixedNow, domain.DefaultTimezone, nil)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if out.FeeAmount != 0 {
		t.Errorf("fee %v, want 0", out.FeeAmount)
	}
	if out.Credited != 70 {
		t.Errorf("credited %v, want 70", out.Credited)
	}
}

func TestCustomerCancellingLateForfeitsTheFee(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	// Two hours away: inside the 24 hour window, so the 50% fee applies.
	id := book(t, db, tenant, instructor, client, "2099-02-01T11:00", "2099-02-01T12:00", 70)

	out, err := CancelAsClient(db, id, fixedNow, domain.DefaultTimezone, nil)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if out.FeeAmount != 35 {
		t.Errorf("fee %v, want 35", out.FeeAmount)
	}
	if out.Credited != 35 {
		t.Errorf("credited %v, want 35", out.Credited)
	}
}

func TestSchoolCancellationBypassesThePolicyEntirely(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	// Two hours away — a customer would forfeit half. The school cannot.
	id := book(t, db, tenant, instructor, client, "2099-02-01T11:00", "2099-02-01T12:00", 70)

	out, err := CancelAsSchool(db, id, ByAdmin, "instructor off sick", fixedNow, domain.DefaultTimezone, nil)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if out.FeeAmount != 0 {
		t.Errorf("the school charged a fee of %v", out.FeeAmount)
	}
	if out.Credited != 70 {
		t.Errorf("credited %v, want the full 70", out.Credited)
	}
	if !out.BySchool {
		t.Error("outcome must be flagged as a school cancellation, which is what makes it refundable")
	}
}

func TestTheReasonIsRecorded(t *testing.T) {
	// "Can't reach — refund" has to say *why*, not just that it happened.
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	id := book(t, db, tenant, instructor, client, "2099-02-09T09:00", "2099-02-09T10:00", 70)

	if _, err := CancelAsSchool(db, id, ByAdmin, "we can't get to that address",
		fixedNow, domain.DefaultTimezone, nil); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	var reason string
	if err := db.QueryRow("SELECT reason FROM cancellations WHERE booking_id = ?", id).
		Scan(&reason); err != nil {
		t.Fatalf("read reason: %v", err)
	}
	if reason != "we can't get to that address" {
		t.Fatalf("reason = %q", reason)
	}
}

func TestNoShowFeeAppliesEvenThoughTheTimeHasPassed(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	id := book(t, db, tenant, instructor, client, "2099-02-10T09:00", "2099-02-10T10:00", 70)

	out, err := MarkNoShow(db, id, fixedNow, domain.DefaultTimezone, nil)
	if err != nil {
		t.Fatalf("no-show: %v", err)
	}
	if out.FeeAmount != 35 {
		t.Errorf("fee %v, want the flat 35", out.FeeAmount)
	}

	var status string
	db.QueryRow("SELECT status FROM bookings WHERE id = ?", id).Scan(&status)
	if status != "no_show" {
		t.Errorf("status %q, want no_show", status)
	}
}

func TestCancellingTwiceDoesNotCreditTwice(t *testing.T) {
	// The unique index on cancellations.booking_id is what makes this safe;
	// without it a double-submit pays the customer out twice.
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	id := book(t, db, tenant, instructor, client, "2099-02-11T09:00", "2099-02-11T10:00", 70)

	if _, err := CancelAsClient(db, id, fixedNow, domain.DefaultTimezone, nil); err != nil {
		t.Fatalf("first cancel: %v", err)
	}
	balanceAfterFirst, _ := AvailableBalance(db, tenant, client)

	_, err := CancelAsClient(db, id, fixedNow, domain.DefaultTimezone, nil)
	if err == nil {
		t.Fatal("a second cancellation should be refused")
	}

	balanceAfterSecond, _ := AvailableBalance(db, tenant, client)
	if balanceAfterSecond != balanceAfterFirst {
		t.Fatalf("balance moved from %v to %v on a repeated cancellation",
			balanceAfterFirst, balanceAfterSecond)
	}

	var rows int
	db.QueryRow("SELECT count(*) FROM cancellations WHERE booking_id = ?", id).Scan(&rows)
	if rows != 1 {
		t.Fatalf("%d cancellation rows exist", rows)
	}
}

func TestCancellingSomethingThatIsNotThere(t *testing.T) {
	db, _, _, _ := testDB(t)
	_, err := CancelAsClient(db, "no-such-booking", fixedNow, domain.DefaultTimezone, nil)
	if !errors.Is(err, ErrBookingNotFound) {
		t.Fatalf("got %v, want ErrBookingNotFound", err)
	}
}

func TestAMissingPolicyChargesNothing(t *testing.T) {
	// Inventing a fee for a business that never configured one would be
	// charging a customer for our own missing data.
	db, tenant, instructor, client := testDB(t)
	db.Exec("DELETE FROM cancellation_policy WHERE tenant_id = ?", tenant)
	id := book(t, db, tenant, instructor, client, "2099-02-12T09:00", "2099-02-12T10:00", 70)

	out, err := CancelAsClient(db, id, fixedNow, domain.DefaultTimezone, nil)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if out.FeeAmount != 0 || out.Credited != 70 {
		t.Fatalf("fee %v credited %v, want 0 and 70", out.FeeAmount, out.Credited)
	}
}

func TestBulkLeaveCancellationReportsFailuresRatherThanHidingThem(t *testing.T) {
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)

	for _, slot := range [][2]string{
		{"2099-03-01T09:00", "2099-03-01T10:00"},
		{"2099-03-02T09:00", "2099-03-02T10:00"},
		{"2099-03-03T09:00", "2099-03-03T10:00"},
	} {
		book(t, db, tenant, instructor, client, slot[0], slot[1], 70)
	}

	res, err := CancelForLeave(db, instructor, "2099-03-01", "2099-03-03",
		ByAdmin, fixedNow, domain.DefaultTimezone, nil)
	if err != nil {
		t.Fatalf("leave: %v", err)
	}
	if res.Cancelled != 3 {
		t.Errorf("cancelled %d, want 3", res.Cancelled)
	}
	if res.Failed != 0 {
		t.Errorf("failed %d, want 0", res.Failed)
	}
	// Full credit each: leave is always a school cancellation.
	if res.Credited != 210 {
		t.Errorf("credited %v, want 210", res.Credited)
	}
}

func TestLeaveCancellationDoesNotStopAtTheFirstFailure(t *testing.T) {
	// One customer cancelling a second earlier must not leave the other
	// forty still booked against a closed school.
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)

	first := book(t, db, tenant, instructor, client, "2099-04-01T09:00", "2099-04-01T10:00", 70)
	book(t, db, tenant, instructor, client, "2099-04-02T09:00", "2099-04-02T10:00", 70)

	// Cancel one ahead of time, so the bulk run hits an already-cancelled row.
	if _, err := CancelAsClient(db, first, fixedNow, domain.DefaultTimezone, nil); err != nil {
		t.Fatalf("pre-cancel: %v", err)
	}

	res, err := CancelForLeave(db, instructor, "2099-04-01", "2099-04-02",
		ByAdmin, fixedNow, domain.DefaultTimezone, nil)
	if err != nil {
		t.Fatalf("leave: %v", err)
	}
	if res.Cancelled != 1 {
		t.Errorf("cancelled %d, want the 1 that was still confirmed", res.Cancelled)
	}
}

func TestClockIsNotUsedForNoticeWhenTheSchoolCancels(t *testing.T) {
	// Notice is recorded for the audit trail, but must not change the money.
	db, tenant, instructor, client := testDB(t)
	seedPolicy(t, db, tenant)
	id := book(t, db, tenant, instructor, client, "2099-02-01T09:30", "2099-02-01T10:30", 70)

	out, err := CancelAsSchool(db, id, ByInstructor, "", fixedNow, domain.DefaultTimezone, nil)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if out.Credited != 70 {
		t.Fatalf("credited %v with half an hour's notice, want 70", out.Credited)
	}

	var notice float64
	db.QueryRow("SELECT notice_hours FROM cancellations WHERE booking_id = ?", id).Scan(&notice)
	if notice <= 0 || notice > 1 {
		t.Errorf("notice_hours = %v, expected about 0.5 for the audit trail", notice)
	}
}

var _ = time.Now
