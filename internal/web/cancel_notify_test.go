package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/config"
	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/store"
	"github.com/srikrishna180/driving-schools/internal/testdb"
)

// These exist because every piece of this worked except the call.
// email.Cancellation and the waiting list's WaitingFor and MarkNotified
// were written, tested in their own packages, and never called from
// anywhere — so a school could cancel a lesson and the customer learnt
// about it by turning up to a closed school, and people joined the
// waiting list and were never contacted.
//
// A unit test of either function would still pass today. These drive the
// HTTP endpoint and assert on what left the building.

// postbox records what was sent, safely, since mail goes out on its own
// goroutine so a slow send cannot hold up the response.
type postbox struct {
	mu   sync.Mutex
	sent []email.Message
}

func (p *postbox) Send(_ context.Context, m email.Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, m)
}

// waitFor polls until n messages have arrived, or gives up. Polling
// rather than sleeping a fixed time: fast when it works, and it still
// fails rather than hanging when it doesn't.
func (p *postbox) waitFor(t *testing.T, n int, why string) []email.Message {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.mu.Lock()
		got := append([]email.Message(nil), p.sent...)
		p.mu.Unlock()
		if len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: wanted %d message(s), got %d", why, n, len(got))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (p *postbox) countWith(substr string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	var n int
	for _, m := range p.sent {
		if strings.Contains(m.Subject, substr) {
			n++
		}
	}
	return n
}

func serverWithPostbox(t *testing.T) (*Server, http.Handler, *postbox) {
	t.Helper()
	db, err := store.Open(testdb.Open(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	box := &postbox{}
	s := New(db, config.DriveAcademy, auth.NewManager(db, "test-secret"), nil,
		"test-secret", "http://localhost:8080", nil, "", box)
	return s, s.Routes(http.Dir(".")), box
}

// bookingOn inserts a confirmed booking and returns its id.
func bookingOn(t *testing.T, s *Server, instructorID, clientID, start, end string) string {
	t.Helper()
	var tenantID string
	if err := s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID); err != nil {
		t.Fatalf("tenant: %v", err)
	}
	id := "bk_notify_" + strings.ReplaceAll(start, ":", "")
	if _, err := s.db.Exec(`
		INSERT INTO bookings (id, tenant_id, instructor_id, client_id,
		                      start_time, end_time, price, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 70, 'confirmed', '2026-01-01T09:00')`,
		id, tenantID, instructorID, clientID, start, end); err != nil {
		t.Fatalf("insert booking: %v", err)
	}
	return id
}

func TestCancellingTellsTheCustomer(t *testing.T) {
	s, h, box := serverWithPostbox(t)
	inst := instructorNamed(t, s, "Ivan Instructor")
	client := clientOf(t, s, "user1@user1.com")
	id := bookingOn(t, s, inst, client, "2097-04-10T10:00", "2097-04-10T11:00")

	req := httptest.NewRequest("POST", "/bookings/"+id+"/action",
		strings.NewReader("intent=cancel_school"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(signIn(t, s, "owner@owner.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK && w.Code != http.StatusSeeOther {
		t.Fatalf("cancel: status %d", w.Code)
	}

	msgs := box.waitFor(t, 1, "a school cancellation must email the customer")
	m := msgs[0]
	if !strings.Contains(strings.ToLower(m.Subject), "cancel") {
		t.Errorf("subject does not mention the cancellation: %q", m.Subject)
	}
	// The money is the part they actually want to know.
	if !strings.Contains(m.Body, "70") {
		t.Errorf("the email does not say what happened to their $70:\n%s", m.Body)
	}
}

func TestCancellingTellsTheWaitingList(t *testing.T) {
	s, h, box := serverWithPostbox(t)
	inst := instructorNamed(t, s, "Ivan Instructor")
	booked := clientOf(t, s, "user1@user1.com")
	waiting := clientOf(t, s, "user2@user2.com")

	const day = "2097-04-11"
	id := bookingOn(t, s, inst, booked, day+"T10:00", day+"T11:00")

	var tenantID string
	s.db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)
	if err := booking.JoinWaitlist(s.db, tenantID, inst, waiting, day); err != nil {
		t.Fatalf("join waiting list: %v", err)
	}

	cancelAsOwner(t, s, h, id)

	// One for the customer, one for the person waiting.
	box.waitFor(t, 2, "a cancellation must tell both the customer and the waiting list")
	if got := box.countWith("come free"); got != 1 {
		t.Fatalf("wanted 1 slot-opened email, got %d", got)
	}

	// Now the rule that makes this bearable to receive: a second
	// cancellation the same day must not tell them again. Being told
	// twice about a slot somebody else already took is worse than not
	// being told at all.
	id2 := bookingOn(t, s, inst, booked, day+"T14:00", day+"T15:00")
	cancelAsOwner(t, s, h, id2)
	box.waitFor(t, 3, "the second cancellation still emails its own customer")

	if got := box.countWith("come free"); got != 1 {
		t.Errorf("the waiting list was emailed %d times; it must be told once", got)
	}
}

func cancelAsOwner(t *testing.T, s *Server, h http.Handler, bookingID string) {
	t.Helper()
	req := httptest.NewRequest("POST", "/bookings/"+bookingID+"/action",
		strings.NewReader("intent=cancel_school"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(signIn(t, s, "owner@owner.com"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK && w.Code != http.StatusSeeOther {
		t.Fatalf("cancel %s: status %d", bookingID, w.Code)
	}
}

// instructorNamed looks one up by the name the seed gives them.
func instructorNamed(t *testing.T, s *Server, name string) string {
	t.Helper()
	var id string
	if err := s.db.QueryRow(`SELECT id FROM instructors WHERE name = ?`, name).Scan(&id); err != nil {
		t.Fatalf("finding %s: %v", name, err)
	}
	return id
}
