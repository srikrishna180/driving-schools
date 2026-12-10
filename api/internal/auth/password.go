// Package auth reimplements the parts of better-auth this app relies on:
// password verification, session cookies, and looking a session up.
//
// The hard constraint is that existing customers must keep signing in. Their
// password hashes were written by better-auth and cannot be recomputed —
// nobody knows the plaintext — so this has to produce byte-identical results
// from the same inputs. Every parameter below was determined by hashing a
// known password and comparing against a hash the TypeScript app had already
// stored, not from reading its source or its docs.
package auth

import (
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"

	"golang.org/x/crypto/scrypt"
	"golang.org/x/text/unicode/norm"
)

// better-auth's scrypt parameters.
//
// r=16 is unusual — most scrypt code uses r=8 — and it is why this needs
// ~33MB of working memory per hash, above Node's own default limit. Getting
// it wrong does not error; it silently produces a different key and locks
// every existing customer out of their account.
const (
	scryptN     = 16384
	scryptR     = 16
	scryptP     = 1
	scryptKeyLn = 64
)

// HashPassword produces a hash in better-auth's stored format, so a password
// set by the Go app can still be verified by the TypeScript one while both
// are running.
func HashPassword(password string, salt string) string {
	return salt + ":" + hex.EncodeToString(derive(password, salt))
}

// VerifyPassword checks a password against a stored "salt:key" hash.
//
// Returns false rather than an error for a malformed hash: a caller must not
// be able to tell a corrupt row from a wrong password, or the difference
// becomes a way to probe which accounts exist.
func VerifyPassword(stored, password string) bool {
	salt, want, ok := strings.Cut(stored, ":")
	if !ok || salt == "" || want == "" {
		return false
	}
	wantBytes, err := hex.DecodeString(want)
	if err != nil {
		return false
	}
	// Constant time: a timing difference leaks how much of the key matched,
	// which is enough to recover it byte by byte.
	return subtle.ConstantTimeCompare(derive(password, salt), wantBytes) == 1
}

// derive runs scrypt exactly the way better-auth does.
func derive(password, salt string) []byte {
	// Two details that each silently break compatibility:
	//
	//  1. The salt is used as its hex *string*, not decoded to the 16 bytes
	//     it represents. So the scrypt salt is 32 ASCII characters.
	//  2. The password is NFKC-normalised first, so visually identical
	//     accented characters produce the same key whatever the user's
	//     keyboard emitted.
	key, err := scrypt.Key(
		[]byte(norm.NFKC.String(password)),
		[]byte(salt),
		scryptN, scryptR, scryptP, scryptKeyLn,
	)
	if err != nil {
		// Only possible from invalid parameters, which are constants here.
		panic(fmt.Sprintf("auth: scrypt parameters rejected: %v", err))
	}
	return key
}
