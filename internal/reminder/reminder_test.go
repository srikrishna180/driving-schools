package reminder

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/srikrishna180/driving-schools/internal/email"
	"github.com/srikrishna180/driving-schools/internal/store"
	"github.com/srikrishna180/driving-schools/internal/testdb"
)

type recorder struct {
	mu   sync.Mutex
	sent []email.Message
}

func (r *recorder) Send(_ context.Context, m email.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, m)
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sent)
}

func (r *recorder) last() email.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.sent) == 0 {
		return email.Message{}
	}
	return r.sent[len(r.sent)-1]
}

// fixture returns a sender whose clock is pinned, plus the database.
func fixture(t *testing.T) (*Sender, *store.DB, *recorder) {
	t.Helper()
	db, err := store.Open(testdb.Open(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	rec := &recorder{}
	// A Monday at 09:00 Brisbane time.
	now := time.Date(2097, 3, 4, 9, 0, 0, 0, time.FixedZone("AEST", 10*3600))

	return &Sender{
		DB: db.DB, Mail: rec,
		SchoolName: "Test Driving School", Timezone: "Australia/Brisbane",
		BookingWord: "lesson", LeadHours: 24,
		Now: func() time.Time { return now },
	}, db, rec
}

// seed puts one confirmed booking at the given wall-clock time.
func seed(t *testing.T, db *store.DB, start string) string {
	t.Helper()
	var tenantID, instructorID, clientID string
	db.QueryRow("SELECT id FROM tenants LIMIT 1").Scan(&tenantID)
	db.QueryRow(`SELECT id FROM instructors WHERE deactivated_at IS NULL LIMIT 1`).Scan(&instructorID)
	db.QueryRow(`SELECT id FROM clients WHERE email IS NOT NULL AND email != '' LIMIT 1`).Scan(&clientID)

	id := "bk_" + strings.ReplaceAll(start, ":", "")
	_, err := db.Exec(`
		INSERT INTO bookings (id, tenant_id, instructor_id, client_id,
		                      start_time, end_time, price, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 70, 'confirmed', '2097-01-01T09:00')`,
		id, tenantID, instructorID, clientID, start, start)
	if err != nil {
		t.Fatalf("seeding a booking at %s: %v", start, err)
	}
	return id
}

func TestARemindersGoesOutTheDayBefore(t *testing.T) {
	s, db, rec := fixture(t)
	id := seed(t, db, "2097-03-05T09:00") // 24h away exactly

	if n := s.Run(context.Background()); n != 1 {
		t.Fatalf("sent %d reminders, want 1", n)
	}
	m := rec.last()
	if !strings.Contains(m.Subject, "tomorrow") {
		t.Errorf("subject does not say tomorrow: %q", m.Subject)
	}
	if !strings.Contains(m.Body, "5 March") {
		t.Errorf("body does not carry the date:\n%s", m.Body)
	}

	var stamped *string
	db.QueryRow("SELECT reminder_sent_at FROM bookings WHERE id = ?", id).Scan(&stamped)
	if stamped == nil {
		t.Error("the booking was not stamped, so it will be reminded again")
	}
}

// The property that matters most. A duplicate reminder is worse than a
// missing one: it makes people doubt the first.
func TestNobodyIsRemindedTwice(t *testing.T) {
	s, db, rec := fixture(t)
	seed(t, db, "2097-03-05T09:00")

	for i := 0; i < 5; i++ {
		s.Run(context.Background())
	}
	if got := rec.count(); got != 1 {
		t.Errorf("five passes sent %d reminders, want 1", got)
	}
}

// Two senders racing — a restart overlapping the old process, or a tick
// that fires while the previous one is still going.
func TestConcurrentRunsStillSendOnlyOne(t *testing.T) {
	s, db, rec := fixture(t)
	seed(t, db, "2097-03-05T09:00")

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Run(context.Background())
		}()
	}
	wg.Wait()

	if got := rec.count(); got != 1 {
		t.Errorf("concurrent passes sent %d reminders, want 1", got)
	}
}

func TestWhatIsNotReminded(t *testing.T) {
	cases := []struct {
		name  string
		start string
		setup func(*store.DB, string)
	}{
		{"further away than the lead window", "2097-03-09T09:00", nil},
		{"already in the past", "2097-03-03T09:00", nil},
		{
			// A cancelled lesson is not happening, so reminding somebody
			// to attend it is worse than silence.
			name: "cancelled", start: "2097-03-05T11:00",
			setup: func(db *store.DB, id string) {
				db.Exec("UPDATE bookings SET status = 'cancelled' WHERE id = ?", id)
			},
		},
		{
			name: "the learner has no email", start: "2097-03-05T13:00",
			setup: func(db *store.DB, id string) {
				db.Exec(`UPDATE clients SET email = '' WHERE id =
				         (SELECT client_id FROM bookings WHERE id = ?)`, id)
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, db, rec := fixture(t)
			id := seed(t, db, c.start)
			if c.setup != nil {
				c.setup(db, id)
			}
			if n := s.Run(context.Background()); n != 0 {
				t.Errorf("sent %d reminders for a booking that is %s", n, c.name)
			}
			if rec.count() != 0 {
				t.Errorf("mail went out for a booking that is %s", c.name)
			}
		})
	}
}

// A sender with nothing to do must not touch anything.
func TestAQuietDaySendsNothing(t *testing.T) {
	s, _, rec := fixture(t)
	if n := s.Run(context.Background()); n != 0 {
		t.Errorf("sent %d reminders with no bookings", n)
	}
	if rec.count() != 0 {
		t.Error("mail went out with no bookings")
	}
}

var _ = sql.ErrNoRows

// "Tomorrow" has to mean tomorrow. The sender runs on a ticker, so a
// lesson at 11pm can be picked up at 3am the same morning — nineteen hours
// away, inside the lead window, and still today. Telling somebody their
// lesson is tomorrow when it is this evening is how they miss it.
func TestItSaysTodayWhenTheLessonIsToday(t *testing.T) {
	s, db, rec := fixture(t)
	// The pinned clock is 09:00 on 4 March; this is 20:00 the same day.
	seed(t, db, "2097-03-04T20:00")

	if n := s.Run(context.Background()); n != 1 {
		t.Fatalf("sent %d reminders, want 1", n)
	}
	m := rec.last()
	if strings.Contains(m.Subject, "tomorrow") || strings.Contains(m.Body, "tomorrow") {
		t.Errorf("a lesson later the same day was called tomorrow:\n%s\n%s", m.Subject, m.Body)
	}
	if !strings.Contains(m.Body, "today") {
		t.Errorf("a lesson later the same day was not called today:\n%s", m.Body)
	}
}

func TestItSaysTomorrowWhenTheLessonIsTomorrow(t *testing.T) {
	s, db, rec := fixture(t)
	seed(t, db, "2097-03-05T09:00")

	s.Run(context.Background())
	if m := rec.last(); !strings.Contains(m.Body, "tomorrow") {
		t.Errorf("a lesson the next day was not called tomorrow:\n%s", m.Body)
	}
}
