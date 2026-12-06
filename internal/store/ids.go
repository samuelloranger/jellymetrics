package store

import (
	"crypto/rand"
	"encoding/hex"
)

// newID returns a random 128-bit identifier. IDs only need to be unique inside
// one local database, so a random hex string is enough and avoids a UUID
// dependency at the call sites.
func newID() string {
	var buf [16]byte
	// crypto/rand.Read is documented never to fail on supported platforms.
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}
