package termtest

import (
	"flag"
	"strconv"
	"testing"

	"pgregory.net/rapid"
)

// MinChecks is the minimum number of generated cases for every TUI property test.
const MinChecks = 100

// Check runs a rapid property with at least MinChecks cases. An explicit
// -rapid.checks value above the minimum is kept.
func Check(t *testing.T, prop func(*rapid.T)) {
	t.Helper()
	raiseChecks()
	rapid.Check(t, prop)
}

func raiseChecks() {
	f := flag.Lookup("rapid.checks")
	if f == nil {
		return
	}
	if n, err := strconv.Atoi(f.Value.String()); err == nil && n >= MinChecks {
		return
	}
	_ = f.Value.Set(strconv.Itoa(MinChecks))
}
