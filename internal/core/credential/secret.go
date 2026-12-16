// Package credential stores provider credentials in a file readable only by
// the current OS user and keeps their values out of logs and API output.
package credential

import "fmt"

const redacted = "[redacted]"

// Secret is a credential value that never prints itself. Use Reveal at the
// single point where the value is sent to a provider or written to disk.
type Secret string

// Reveal returns the underlying value.
func (s Secret) Reveal() string { return string(s) }

// String returns "[redacted]".
func (Secret) String() string { return redacted }

// GoString returns "[redacted]" for %#v.
func (Secret) GoString() string { return redacted }

// Format prints "[redacted]" for every fmt verb.
func (Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redacted)) }

// MarshalJSON encodes the secret as the JSON string "[redacted]".
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }

// MarshalText returns "[redacted]" for text encoders.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
