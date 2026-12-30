package termtest

import (
	"flag"
	"strconv"
	"testing"

	"pgregory.net/rapid"
)

func TestCheckRaisesDefault(t *testing.T) {
	Check(t, func(rt *rapid.T) { _ = rapid.Int().Draw(rt, "n") })
	n, _ := strconv.Atoi(flag.Lookup("rapid.checks").Value.String())
	if n < MinChecks {
		t.Fatalf("checks = %d, want >= %d", n, MinChecks)
	}
}
