package domain

import (
	"crypto/rand"
	"math/big"
)

// nanoid's default alphabet, so ids written by the Go side are
// indistinguishable from the ones the TypeScript app wrote. Both stacks
// share a database during the port and these end up in URLs.
const idAlphabet = "useandom-26T198340PX75pxJACKVERYMINDBUSHWOLF_GQZbfghjklqvwyzrict"

// idLength matches nanoid's default: 21 characters, around 121 bits of
// randomness. Booking ids appear in guest links, so they must not be
// guessable.
const idLength = 21

// NewID returns a collision-resistant identifier.
//
// crypto/rand, not math/rand: these identify bookings and clients, and a
// predictable sequence would let someone walk the database through URLs.
func NewID() string {
	max := big.NewInt(int64(len(idAlphabet)))
	out := make([]byte, idLength)
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			// crypto/rand failing means the system has no entropy source.
			// Returning a weak id would be worse than refusing to continue.
			panic("domain: crypto/rand unavailable: " + err.Error())
		}
		out[i] = idAlphabet[n.Int64()]
	}
	return string(out)
}
