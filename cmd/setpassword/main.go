// Sets a staff password straight on the database.
//
// There is already a password reset in the app, and it is the right way in
// nearly every case. This exists for the one it cannot serve: an owner
// locked out of a deployment whose school has no email set up yet, where a
// reset link has nowhere to go.
//
// It is deliberately a separate binary rather than a flag on the server:
// nothing that can set anybody's password should be reachable from a
// running web process, and this one only runs when somebody with shell
// access on the box types it.
//
// It revokes every existing session for that user, because the reason for
// running it is usually that somebody should no longer be signed in.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/srikrishna180/driving-schools/internal/auth"
	"github.com/srikrishna180/driving-schools/internal/store"
)

func main() {
	dbPath := flag.String("db", "", "path to the school's app.db")
	email := flag.String("email", "", "the account's email address")
	password := flag.String("password", "", "the new password")
	flag.Parse()

	if *dbPath == "" || *email == "" || *password == "" {
		flag.Usage()
		os.Exit(2)
	}

	db, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open %s: %v", *dbPath, err)
	}
	defer db.Close()

	var userID, name string
	err = db.QueryRow(
		"SELECT id, name FROM user WHERE lower(email) = ?",
		strings.ToLower(strings.TrimSpace(*email)),
	).Scan(&userID, &name)
	if err != nil {
		// Said plainly. This is a shell tool run by somebody who already
		// has the database open in front of them, so the reticence the
		// web app shows about which addresses exist buys nothing here.
		log.Fatalf("no account for %s: %v", *email, err)
	}

	now := time.Now()
	manager := auth.NewManager(db, "unused-no-sessions-are-minted-here")
	if err := manager.SetPassword(userID, *password, now); err != nil {
		log.Fatalf("set password: %v", err)
	}
	if _, err := db.Exec("DELETE FROM session WHERE user_id = ?", userID); err != nil {
		log.Fatalf("revoke sessions: %v", err)
	}

	fmt.Printf("password set for %s (%s); every session revoked\n", *email, name)
}
