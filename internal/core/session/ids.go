package session

import (
	"crypto/rand"
	"fmt"
	"time"
)

// Id prefixes.
const (
	PrefixSession = "ses_"
	PrefixMessage = "msg_"
	PrefixPart    = "prt_"
)

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// idBody is the length of the encoded part of an id.
const idBody = 26

// NewSessionID returns a new sortable random session id.
func NewSessionID() string { return newID(PrefixSession, time.Now()) }

// NewMessageID returns a new sortable random message id.
func NewMessageID() string { return newID(PrefixMessage, time.Now()) }

// NewPartID returns a new sortable random part id.
func NewPartID() string { return newID(PrefixPart, time.Now()) }

// newID encodes 48 bits of unix-millisecond time followed by 80 random bits
// as 26 Crockford base32 characters (130 bits, the top 2 are zero), so ids
// sort by creation millisecond.
func newID(prefix string, t time.Time) string {
	var b [16]byte
	ms := uint64(t.UnixMilli())
	for i := 0; i < 6; i++ {
		b[i] = byte(ms >> (8 * (5 - i)))
	}
	if _, err := rand.Read(b[6:]); err != nil {
		panic(fmt.Sprintf("session: crypto/rand failed: %v", err))
	}
	out := make([]byte, idBody)
	// Walk the 128-bit value from the least significant bit, 5 bits per char.
	bitPos := 0
	for i := idBody - 1; i >= 0; i-- {
		var v byte
		for k := 0; k < 5; k++ {
			p := bitPos + k
			if p >= 128 {
				break
			}
			byteIdx := 15 - p/8
			bit := (b[byteIdx] >> (p % 8)) & 1
			v |= bit << k
		}
		out[i] = crockford[v]
		bitPos += 5
	}
	return prefix + string(out)
}

// DefaultTitle returns the title used when a session is created without one.
func DefaultTitle(t time.Time) string {
	return "New session \u2013 " + t.UTC().Format(time.RFC3339)
}
