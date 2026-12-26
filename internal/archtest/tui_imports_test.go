package archtest

import (
	"fmt"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const corePfx = modulePath + "/internal/core"

// tuiCoreAllowed lists the only internal/core packages the TUI may import
// (Requirements 19.7, 19.8). Both exist: internal/core/httpapi/contract and
// internal/core/event.
var tuiCoreAllowed = []string{
	corePfx + "/httpapi/contract",
	corePfx + "/event",
}

// isTUIFile reports whether a module-relative file belongs to the TUI:
// anything under internal/tui, or cmd/bellu/tui*.go.
func isTUIFile(rel string) bool {
	if rel == "internal/tui" || strings.HasPrefix(rel, "internal/tui/") {
		return true
	}
	if path.Dir(rel) == "cmd/bellu" && strings.HasPrefix(path.Base(rel), "tui") {
		return true
	}
	return false
}

func tuiCoreImportAllowed(p string) bool {
	for _, a := range tuiCoreAllowed {
		if p == a || strings.HasPrefix(p, a+"/") {
			return true
		}
	}
	return false
}

// tuiImportViolations returns one message per forbidden internal/core import
// in TUI files, naming the importing package and the imported package.
func tuiImportViolations(files []srcFile) []string {
	var bad []string
	for _, f := range files {
		if !isTUIFile(f.rel) {
			continue
		}
		for p := range importPaths(f.file) {
			if (p == corePfx || strings.HasPrefix(p, corePfx+"/")) && !tuiCoreImportAllowed(p) {
				bad = append(bad, fmt.Sprintf("package %s (%s) imports %s; the TUI may import only %s",
					f.dir, f.rel, p, strings.Join(tuiCoreAllowed, ", ")))
			}
		}
	}
	sort.Strings(bad)
	return bad
}

// Requirements 19.7, 19.8: the TUI talks to the core only through the HTTP
// contract and event types.
func TestTUIImportsOnlyContractAndEvent(t *testing.T) {
	for _, b := range tuiImportViolations(parseModule(t)) {
		t.Error(b)
	}
}

func TestTUIImportRuleRejectsFixture(t *testing.T) {
	fp := filepath.Join("testdata", "tuiforbidden", "forbidden.go")
	f, err := parser.ParseFile(token.NewFileSet(), fp, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	const importer = "internal/tui/fixture"
	got := tuiImportViolations([]srcFile{{dir: importer, rel: importer + "/forbidden.go", file: f}})
	if len(got) != 1 {
		t.Fatalf("want exactly 1 violation, got %d: %v", len(got), got)
	}
	for _, want := range []string{importer, corePfx + "/agent"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("message %q lacks %q", got[0], want)
		}
	}

	// The same file outside the TUI is not subject to the rule.
	if v := tuiImportViolations([]srcFile{{dir: "internal/other", rel: "internal/other/x.go", file: f}}); len(v) != 0 {
		t.Errorf("non-TUI file flagged: %v", v)
	}
	// cmd/bellu/tui*.go is covered; other cmd/bellu files are not.
	if !isTUIFile("cmd/bellu/tui_run.go") || isTUIFile("cmd/bellu/main.go") {
		t.Error("cmd/bellu/tui*.go matching is wrong")
	}
}
