package event

import (
	"encoding/json"
	"sort"
	"sync"
)

// Violation is one Event_Stream message that does not match the API_Contract.
type Violation struct {
	Type   string // message type
	Field  string // payload field path, "type" for an unknown type
	Reason string
}

// String names the message type and the mismatched field.
func (v Violation) String() string {
	return v.Type + ": " + v.Field + ": " + v.Reason
}

// Checker validates one published message against the contract and returns
// every mismatch.
type Checker func(typ string, data json.RawMessage) []Violation

var (
	confMu         sync.Mutex
	confCheck      Checker
	confViolations []Violation
)

// EnableConformance makes every Bus.Publish run check and record its
// violations. It is meant for test builds: production code never calls it, so
// Publish stays a no-op there. It returns a function that disables the check.
func EnableConformance(check Checker) (disable func()) {
	confMu.Lock()
	confCheck = check
	confViolations = nil
	confMu.Unlock()
	return func() {
		confMu.Lock()
		confCheck = nil
		confMu.Unlock()
	}
}

// Violations returns the violations recorded since EnableConformance, sorted
// by type, field and reason.
func Violations() []Violation {
	confMu.Lock()
	out := append([]Violation(nil), confViolations...)
	confMu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		if a.Field != b.Field {
			return a.Field < b.Field
		}
		return a.Reason < b.Reason
	})
	return out
}

// observe is called by Publish for each message.
func observe(typ string, data json.RawMessage) {
	confMu.Lock()
	check := confCheck
	confMu.Unlock()
	if check == nil {
		return
	}
	vs := check(typ, data)
	if len(vs) == 0 {
		return
	}
	confMu.Lock()
	confViolations = append(confViolations, vs...)
	confMu.Unlock()
}
