// Package store owns the database connection and the pragmas that make
// SQLite behave the way this app assumes. Queries live with the feature that
// needs them; what lives here is the connection itself.
package store

import (
	"database/sql"
	"fmt"
	"github.com/srikrishna180/driving-schools/internal/schema"

	_ "modernc.org/sqlite"
)

// DB wraps *sql.DB so callers depend on this package rather than on which
// driver happens to be underneath.
type DB struct {
	*sql.DB
}

// Open connects to the SQLite file and applies the pragmas.
//
// Pure-Go driver on purpose: it builds with CGO_ENABLED=0, which is what
// makes the deployed artifact a single static binary in a scratch image
// rather than a Node runtime with a compiled native module. The C library is
// faster, but this app runs single-digit queries per request against a local
// file and would never notice.
//
// The file and schema are shared with the TypeScript app during the port.
// Migrations stay in drizzle/ and are applied by that side; nothing here
// creates or alters a table, so there is exactly one definition of the
// schema and no chance of the two drifting.
func Open(path string) (*DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	pragmas := []string{
		// WAL lets a reader and a writer work at once, which is the normal
		// case here: a Stripe webhook landing while somebody is booking.
		"PRAGMA journal_mode = WAL",
		// Without this the second writer fails instantly with SQLITE_BUSY
		// instead of waiting its turn.
		"PRAGMA busy_timeout = 5000",
		// SQLite ignores declared foreign keys unless asked. The schema
		// relies on them.
		"PRAGMA foreign_keys = ON",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", p, err)
		}
	}

	// One writer at a time. SQLite serialises writes anyway; letting the Go
	// pool open several connections just converts that into SQLITE_BUSY
	// errors under load. Reads still go through the same pool, and WAL means
	// they are not blocked by the writer.
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping %s: %w", path, err)
	}

	// Before anything reads or writes. The app is deployed by replacing a
	// binary, so a schema change has to apply itself on boot — there is no
	// separate migrate step for anyone to forget.
	if err := schema.Apply(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrating %s: %w", path, err)
	}

	return &DB{db}, nil
}

// Tx runs fn inside a transaction, rolling back on error or panic.
//
// `BEGIN IMMEDIATE` rather than the default deferred begin: a deferred
// transaction takes its write lock only at the first write, so two callers
// can both read "that slot is free" and then both insert. Taking the lock up
// front is what makes the clash check and the insert one atomic decision.
func (d *DB) Tx(fn func(*sql.Tx) error) (err error) {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	if _, err = tx.Exec("ROLLBACK; BEGIN IMMEDIATE"); err != nil {
		tx.Rollback()
		return fmt.Errorf("begin immediate: %w", err)
	}

	defer func() {
		if p := recover(); p != nil {
			tx.Rollback()
			panic(p)
		}
		if err != nil {
			tx.Rollback()
		}
	}()

	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
