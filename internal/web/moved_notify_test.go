package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Moving a booking sent nothing at all. The row changed and the only
// record the customer held — the confirmation naming the old time —
// quietly became wrong, which ends with somebody turning up on the
// wrong day for a lesson they already paid for.
func TestMovingABookingTellsTheCustomer(t *testing.T) {
	s, h, box := serverWithPostbox(t)

	inst := instructorNamed(t, s, "Ivan Instructor")
	client := clientOf(t, s, "user1@user1.com")
	// Far enough out that the notice period cannot refuse the move.
	id := bookingOn(t, s, inst, client, "2097-06-11T10:00", "2097-06-11T11:00")

	req := httptest.NewRequest("POST", "/my-bookings/"+id+"/reschedule",
		strings.NewReader("start=2097-06-18T14:00"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(signIn(t, s, "user1@user1.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusSeeOther {
		t.Fatalf("the move itself failed: %d\n%s", w.Code,
			firstLines(w.Body.String(), 3))
	}

	sent := box.waitFor(t, 1, "a notice that the booking moved")
	m := sent[0]

	// The new time has to be findable without opening the mail: an inbox
	// list is where people check "when is it again?".
	if !strings.Contains(m.Subject, "moved") {
		t.Errorf("subject does not say it moved: %q", m.Subject)
	}

	// Both times, because "your lesson has moved" invites the question
	// "moved from what?" — and somebody who moved two bookings needs to
	// know which this is.
	for _, want := range []string{"18 ", "11 "} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("body does not mention %q — it must state both the old "+
				"and the new time:\n%s", want, m.Body)
		}
	}
	if !strings.Contains(m.Body, "Was:") || !strings.Contains(m.Body, "Now:") {
		t.Errorf("body does not contrast the two times:\n%s", m.Body)
	}
}

// Moving keeps the booking's id, price and payment. Naming an amount
// again reads as a second charge, which is the thing a customer fears
// when an unexpected email about money arrives.
func TestTheMovedNoticeDoesNotLookLikeASecondCharge(t *testing.T) {
	s, h, box := serverWithPostbox(t)

	inst := instructorNamed(t, s, "Ivan Instructor")
	client := clientOf(t, s, "user1@user1.com")
	id := bookingOn(t, s, inst, client, "2097-07-11T10:00", "2097-07-11T11:00")

	req := httptest.NewRequest("POST", "/my-bookings/"+id+"/reschedule",
		strings.NewReader("start=2097-07-18T14:00"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(signIn(t, s, "user1@user1.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusSeeOther {
		t.Skipf("move refused: %d", w.Code)
	}

	m := box.waitFor(t, 1, "the moved notice")[0]
	for _, money := range []string{"$", "paid", "due", "charge"} {
		if strings.Contains(strings.ToLower(m.Body), money) {
			t.Errorf("the notice mentions %q, which reads as a new charge "+
				"for a booking that kept its payment:\n%s", money, m.Body)
		}
	}
}

// An account holder's notice must not carry the signed guest link,
// which 404s for them — the same bug the confirmation email had.
func TestTheMovedNoticeLinksSomewhereThatWorks(t *testing.T) {
	s, h, box := serverWithPostbox(t)

	inst := instructorNamed(t, s, "Ivan Instructor")
	client := clientOf(t, s, "user1@user1.com")
	id := bookingOn(t, s, inst, client, "2097-08-11T10:00", "2097-08-11T11:00")

	req := httptest.NewRequest("POST", "/my-bookings/"+id+"/reschedule",
		strings.NewReader("start=2097-08-18T14:00"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(signIn(t, s, "user1@user1.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusSeeOther {
		t.Skipf("move refused: %d", w.Code)
	}

	m := box.waitFor(t, 1, "the moved notice")[0]
	if strings.Contains(m.Body, "token=") {
		t.Errorf("an account holder was sent a guest link, which 404s for "+
			"them:\n%s", m.Body)
	}
}
