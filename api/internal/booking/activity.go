package booking

import (
	"log/slog"
	"time"

	"github.com/srikrishna180/driving-schools/internal/domain"
	"github.com/srikrishna180/driving-schools/internal/store"
)

// The activity log is APPEND-ONLY. Nothing updates or deletes a row.
//
// A log you can edit answers no questions. The other tables say what a
// booking looks like now; this says who changed it, which is the only way
// to settle "I never cancelled that" three weeks later.

// ActorType says who did it. The column is a NOT NULL enum, and the values
// have to match what the TypeScript app writes while both stacks share a
// database.
type ActorType string

const (
	ActorStaff    ActorType = "staff"
	ActorCustomer ActorType = "customer"
	ActorGuest    ActorType = "guest"
	ActorSystem   ActorType = "system"
)

// Activity is one recorded action.
type Activity struct {
	ID        string
	Action    string
	ActorType string
	ActorName string
	Summary   string
	Subject   string
	CreatedAt string
}

// sqlTimestamp formats a time the way this database stores one.
//
// "2026-08-30 22:54:59" in UTC — what SQLite's own CURRENT_TIMESTAMP
// produces, and what the TypeScript app has already written. Epoch
// milliseconds here would sort and display as nonsense beside the existing
// rows, and the two stacks read the same table.
func sqlTimestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05")
}

// Log records an action.
//
// Never returns an error, and is called AFTER the thing it describes has
// committed. A failure to log must not undo a cancellation or a refund —
// losing the audit line is bad, losing the refund is worse.
func Log(db *store.DB, tenantID string, actor ActorType, actorName, action, summary,
	subjectType, subjectID string, now time.Time) {

	if actorName == "" {
		// NOT NULL, and an empty name in an audit trail is worse than an
		// honest placeholder.
		actorName = "unknown"
	}

	_, err := db.Exec(`
		INSERT INTO activity_log (
			id, tenant_id, actor_type, actor_name, action, summary,
			subject_type, subject_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		domain.NewID(), tenantID, string(actor), actorName, action, summary,
		nullIfEmpty(subjectType), nullIfEmpty(subjectID), sqlTimestamp(now))
	if err != nil {
		// Loud, because a silently broken audit trail is discovered at the
		// worst possible moment.
		slog.Error("could not write to the activity log",
			"action", action, "summary", summary, "err", err)
	}
}

// RecentActivity reads the log, newest first.
func RecentActivity(db *store.DB, tenantID string, limit int) ([]Activity, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := db.Query(`
		SELECT id, action, actor_type, actor_name, summary,
		       coalesce(subject_id, ''), created_at
		FROM activity_log WHERE tenant_id = ?
		ORDER BY created_at DESC LIMIT ?`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Activity
	for rows.Next() {
		var a Activity
		if err := rows.Scan(&a.ID, &a.Action, &a.ActorType, &a.ActorName,
			&a.Summary, &a.Subject, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
