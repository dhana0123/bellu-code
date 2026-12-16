package main

import (
	"strings"
	"testing"
)

const (
	tDep1 = "@vendor/plugin-" + "open" + "code"
	tDep2 = "@vendor/" + "open" + "code"
)

func depRoot(t *testing.T, report string) (string, []string) {
	root := t.TempDir()
	write(t, root, depListPath, "# comment\n"+tDep1+"\n\n"+tDep2+"\n")
	write(t, root, depReportPath, report)
	return root, []string{depListPath, depReportPath}
}

func TestDependencyReportComplete(t *testing.T) {
	root, files := depRoot(t, "| Dependency | Dependent | Replacement | Reason |\n|---|---|---|---|\n"+
		"| `"+tDep1+"` | `@x/desktop` | dropped | no Main_Screen uses it |\n"+
		"| `"+tDep2+"` | `@x/site` | `@bellucode/own` | |\n")
	ms, err := CheckDependencyReport(root, files)
	if err != nil || len(ms) != 0 {
		t.Fatalf("got %v %v", lines(ms), err)
	}
}

func TestDependencyReportMissingAndIncomplete(t *testing.T) {
	root, files := depRoot(t, "| `"+tDep1+"` | `@x/desktop` | dropped | |\n")
	ms, _ := CheckDependencyReport(root, files)
	got := strings.Join(lines(ms), "\n")
	for _, want := range []string{"incomplete entry for " + tDep1 + ": dropped without a reason", "missing entry for " + tDep2} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	root, files = depRoot(t, "| `"+tDep1+"` | | | |\n| `"+tDep2+"` | `@x/site` | | |\n")
	ms, _ = CheckDependencyReport(root, files)
	if len(ms) != 2 || !strings.Contains(ms[0].Matched, "no Reference_Repo dependent, no replacement") ||
		!strings.Contains(ms[1].Matched, "no replacement") {
		t.Fatalf("got %v", lines(ms))
	}
}

func TestDependencyReportUntracked(t *testing.T) {
	ms, _ := CheckDependencyReport(t.TempDir(), nil)
	if len(ms) != 1 {
		t.Fatalf("got %v", lines(ms))
	}
}
