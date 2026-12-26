package pages

import (
	"strings"
	"testing"
)

// A failure line names the request and points to the Diagnostics_Screen
// (Requirements 21.114 and 21.137); a failure without a request names no hint.
func TestFailureLinesNameTheRequestAndPointToDiagnostics(t *testing.T) {
	s := section{name: "findings", err: "boom", req: "GET /api/experimental/findings 500"}
	got := strings.Join(s.lines("r"), "\n")
	for _, want := range []string{"Could not load findings: boom Press r to retry.", RequestPrefix + "GET /api/experimental/findings 500", DiagnosticsHint} {
		if !strings.Contains(got, want) {
			t.Fatalf("lacks %q:\n%s", want, got)
		}
	}
	s.req = ""
	if strings.Contains(strings.Join(s.lines("r"), "\n"), DiagnosticsHint) {
		t.Fatal("no request, no hint")
	}
}
