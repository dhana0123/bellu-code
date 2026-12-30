package parity

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportCountsAndEscaping(t *testing.T) {
	m := Matrix{Rows: []Row{
		{ID: "A-1", Area: "One", Capability: "a|b", Source: SourceReferenceTUI, Status: "same", Mapping: Mapping{Requirements: []string{"1.1"}}},
		{ID: "A-2", Area: "One", Capability: "c", Source: SourceWebApp, Status: "missing", Gap: "spec-gap", Notes: "why", Mapping: Mapping{Exclusion: "an exclusion with enough text"}},
	}}
	out := Report(m)
	for _, want := range []string{"Total rows: 2 (reference TUI: 1, web app: 1).", "| One | 1 | 0 | 0 | 1 | 2 |", `a\|b`, "(web) c", "excluded (spec-gap)", "- **A-2** c. why"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if out != Report(m) {
		t.Error("report is not deterministic")
	}
}

// TestCommittedReportIsCurrent fails when REPORT.md was not regenerated after
// a matrix change. Fix: go run ./tools/tuicheck parity --report
func TestCommittedReportIsCurrent(t *testing.T) {
	want, err := GenerateReport(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(repoRoot, ReportPath))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatal("internal/tui/parity/REPORT.md is stale; run: go run ./tools/tuicheck parity --report")
	}
}

func TestActionCountFailsBelowTheListedNames(t *testing.T) {
	if f := actionFailures(252, 252); len(f) != 0 {
		t.Fatalf("equal counts failed: %v", f)
	}
	if f := actionFailures(252, 253); len(f) != 0 {
		t.Fatalf("more registered failed: %v", f)
	}
	f := actionFailures(252, 251)
	if len(f) != 1 || !strings.Contains(f[0].String(), RuleActionCount) {
		t.Fatalf("failures %v", f)
	}
	if f := CheckActions(); len(f) != 0 {
		t.Fatalf("the real registry fails the count check: %v", f)
	}
}

func TestReportStatesTheActionCount(t *testing.T) {
	listed, registered := ActionCounts()
	want := fmt.Sprintf("lists %d action names of the reference TUI. The Bellu keybinding configuration accepts %d", listed, registered)
	if out := Report(Matrix{}); !strings.Contains(out, want) {
		t.Fatalf("report lacks %q", want)
	}
}
