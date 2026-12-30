package parity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 48: Parity check reports exactly the failing rows
// **Validates: Requirements 16.1, 16.2, 16.3, 16.4, 16.5**

// pcDoc builds a requirements document and returns it with the criteria count per requirement.
func pcDoc(rt *rapid.T) (string, []int) {
	n := rapid.IntRange(1, 5).Draw(rt, "nReq")
	counts := make([]int, n)
	var b strings.Builder
	b.WriteString("# Doc\n\n")
	for i := range counts {
		counts[i] = rapid.IntRange(1, 4).Draw(rt, "nCrit")
		fmt.Fprintf(&b, "### Requirement %d: Title\n\n#### Acceptance Criteria\n\n", i+1)
		for k := 1; k <= counts[i]; k++ {
			fmt.Fprintf(&b, "%d. criterion\n", k)
		}
		b.WriteString("\n")
	}
	return b.String(), counts
}

func pcRef(rt *rapid.T, counts []int) (ref string, valid bool) {
	n := rapid.IntRange(1, len(counts)).Draw(rt, "refReq")
	switch rapid.IntRange(0, 5).Draw(rt, "refKind") {
	case 0:
		return fmt.Sprintf("%d", n), true
	case 1, 2:
		return fmt.Sprintf("%d.%d", n, rapid.IntRange(1, counts[n-1]).Draw(rt, "refCrit")), true
	case 3:
		return fmt.Sprintf("%d", len(counts)+rapid.IntRange(1, 5).Draw(rt, "refOver")), false
	case 4:
		return fmt.Sprintf("%d.%d", n, counts[n-1]+rapid.IntRange(1, 3).Draw(rt, "refCritOver")), false
	default:
		return rapid.SampledFrom([]string{"x", "1.0", "a.b", "1.", ".1"}).Draw(rt, "refBad"), false
	}
}

func pcRow(rt *rapid.T, counts []int, present map[string]bool) Row {
	r := Row{
		ID:         rapid.SampledFrom([]string{"", "a", "b", "c", "d", "e", "f"}).Draw(rt, "id"),
		Capability: rapid.SampledFrom([]string{"cap", "cap two", "", " ", "\t"}).Draw(rt, "cap"),
		Source:     rapid.SampledFrom([]string{SourceReferenceTUI, SourceWebApp, SourceReferenceTUI, SourceWebApp, "elsewhere", ""}).Draw(rt, "src"),
		Status:     rapid.SampledFrom([]string{"", "same", "partial", "missing", "different", "great"}).Draw(rt, "status"),
	}
	for i, n := 0, rapid.IntRange(0, 3).Draw(rt, "nRefs"); i < n; i++ {
		ref, _ := pcRef(rt, counts)
		r.Mapping.Requirements = append(r.Mapping.Requirements, ref)
	}
	for i, n := 0, rapid.IntRange(0, 3).Draw(rt, "nTests"); i < n; i++ {
		r.Mapping.Tests = append(r.Mapping.Tests, fmt.Sprintf("Test%d", rapid.IntRange(0, 7).Draw(rt, "testN")))
	}
	n := rapid.OneOf(
		rapid.SampledFrom([]int{0, 0, 1, 19, 20, 21, 499, 500, 501}),
		rapid.IntRange(0, 600),
	).Draw(rt, "exclLen")
	r.Mapping.Exclusion = strings.Repeat("x", n)
	return r
}

// pcExpected computes the failures every row should produce, as "id: rule" strings.
func pcExpected(rows []Row, counts []int, present map[string]bool) []string {
	reqOK := func(ref string) bool {
		var n, k int
		if _, err := fmt.Sscanf(ref, "%d.%d", &n, &k); err == nil && fmt.Sprintf("%d.%d", n, k) == ref {
			return n >= 1 && n <= len(counts) && k >= 1 && k <= counts[n-1]
		}
		if _, err := fmt.Sscanf(ref, "%d", &n); err == nil && fmt.Sprintf("%d", n) == ref {
			return n >= 1 && n <= len(counts)
		}
		return false
	}
	seen := map[string]int{}
	for _, r := range rows {
		seen[r.ID]++
	}
	reported := map[string]bool{}
	var out []string
	add := func(id, rule string) { out = append(out, id+": "+rule) }
	for _, r := range rows {
		if r.ID == "" {
			add("(empty)", "empty-id")
		} else if seen[r.ID] > 1 && !reported[r.ID] {
			reported[r.ID] = true
			add(r.ID, "duplicate-id")
		}
		if strings.TrimSpace(r.Capability) == "" {
			add(r.ID, "empty-capability")
		}
		if r.Source != "reference-tui" && r.Source != "web-app" {
			add(r.ID, "invalid-source")
		}
		switch r.Status {
		case "", "same", "partial", "missing", "different":
		default:
			add(r.ID, "invalid-status")
		}
		n := len(r.Mapping.Exclusion)
		if len(r.Mapping.Requirements) == 0 && len(r.Mapping.Tests) == 0 && n == 0 {
			add(r.ID, "no-mapping")
		}
		if n > 0 && (n < 20 || n > 500) {
			add(r.ID, "exclusion-length")
		}
		for _, ref := range r.Mapping.Requirements {
			if !reqOK(ref) {
				add(r.ID, "unresolved-requirement:"+ref)
			}
		}
		for _, name := range r.Mapping.Tests {
			if !present[name] {
				add(r.ID, "unresolved-test:"+name)
			}
		}
	}
	sort.Strings(out)
	return out
}

func pcStrings(fs []Failure) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.String())
	}
	sort.Strings(out)
	return out
}

func TestPropertyParityCheckReportsExactlyFailingRows(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		doc, counts := pcDoc(rt)
		present := map[string]bool{}
		for i := 0; i < 8; i++ {
			if rapid.Bool().Draw(rt, "present") {
				present[fmt.Sprintf("Test%d", i)] = true
			}
		}
		rows := rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) Row { return pcRow(rt, counts, present) }), 0, 8).Draw(rt, "rows")

		got := pcStrings(Validate(Matrix{Rows: rows}, ParseRequirements(doc), present))
		want := pcExpected(rows, counts, present)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			rt.Fatalf("failures differ\n got: %q\nwant: %q", got, want)
		}

		// Main: rows without test names, so no go tool is invoked.
		noTests := make([]Row, len(rows))
		for i, r := range rows {
			r.Mapping.Tests = nil
			noTests[i] = r
		}
		root, err := os.MkdirTemp("", "pc")
		if err != nil {
			rt.Fatal(err)
		}
		defer os.RemoveAll(root)
		data, err := json.Marshal(Matrix{Rows: noTests})
		if err != nil {
			rt.Fatal(err)
		}
		for p, c := range map[string][]byte{MatrixPath: data, RequirementsPath: []byte(doc)} {
			full := filepath.Join(root, p)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				rt.Fatal(err)
			}
			if err := os.WriteFile(full, c, 0o644); err != nil {
				rt.Fatal(err)
			}
		}
		var out, errb bytes.Buffer
		code := Main(root, &out, &errb)
		wantFail := pcExpected(noTests, counts, present)
		if (code == 0) != (len(wantFail) == 0) || (code != 0 && code != 1) {
			rt.Fatalf("exit code %d with expected failures %q", code, wantFail)
		}
		for _, f := range wantFail {
			if !strings.Contains(errb.String(), f) {
				rt.Fatalf("stderr missing %q: %s", f, errb.String())
			}
		}
	})
}
