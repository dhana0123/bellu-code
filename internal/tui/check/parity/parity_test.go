package parity

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/check/forbidden"
)

const sampleReqs = `# Doc

### Requirement 1: One

#### Acceptance Criteria

1. first
2. second
   - nested bullet
3. third

### Requirement 2: Two

#### Acceptance Criteria

1. only
`

func sampleRequirements() Requirements { return ParseRequirements(sampleReqs) }

func good(id string) Row {
	return Row{ID: id, Capability: "cap " + id, Source: SourceReferenceTUI,
		Mapping: Mapping{Requirements: []string{"1.1"}}, Status: "same"}
}

func rules(fs []Failure) map[string]string {
	out := map[string]string{}
	for _, f := range fs {
		out[f.RowID] += f.Rule + ";"
	}
	return out
}

func TestParseRequirements(t *testing.T) {
	r := sampleRequirements()
	if r[1] != 3 || r[2] != 1 || len(r) != 2 {
		t.Fatalf("got %v", r)
	}
	for ref, want := range map[string]bool{"1": true, "1.3": true, "1.4": false, "2.1": true, "2.2": false, "3": false, "x": false, "1.0": false, "": false} {
		if got := r.Resolves(ref); got != want {
			t.Errorf("Resolves(%q) = %v, want %v", ref, got, want)
		}
	}
}

func TestValidateAcceptsGoodRows(t *testing.T) {
	m := Matrix{Rows: []Row{good("A"), good("B")}}
	if fs := Validate(m, sampleRequirements(), nil); len(fs) != 0 {
		t.Fatalf("unexpected failures: %v", fs)
	}
}

func TestValidateReportsEachFailingRow(t *testing.T) {
	noMap := good("no-map")
	noMap.Mapping = Mapping{}
	short := good("short")
	short.Mapping = Mapping{Exclusion: "too short"}
	long := good("long")
	long.Mapping = Mapping{Exclusion: strings.Repeat("x", 501)}
	okExcl := good("ok-excl")
	okExcl.Mapping = Mapping{Exclusion: strings.Repeat("x", 20)}
	badReq := good("bad-req")
	badReq.Mapping = Mapping{Requirements: []string{"1.1", "9.9"}}
	badTest := good("bad-test")
	badTest.Mapping = Mapping{Tests: []string{"TestExists", "TestMissing"}}
	badSrc := good("bad-src")
	badSrc.Source = "elsewhere"
	noCap := good("no-cap")
	noCap.Capability = " "
	badStatus := good("bad-status")
	badStatus.Status = "great"

	m := Matrix{Rows: []Row{good("dup"), good("dup"), noMap, short, long, okExcl, badReq, badTest, badSrc, noCap, badStatus, good("fine")}}
	got := rules(Validate(m, sampleRequirements(), map[string]bool{"TestExists": true}))
	want := map[string]string{
		"dup":        RuleDuplicateID + ";",
		"no-map":     RuleNoMapping + ";",
		"short":      RuleExclusionLength + ";",
		"long":       RuleExclusionLength + ";",
		"bad-req":    "unresolved-requirement:9.9;",
		"bad-test":   "unresolved-test:TestMissing;",
		"bad-src":    RuleInvalidSource + ";",
		"no-cap":     RuleEmptyCapability + ";",
		"bad-status": RuleInvalidStatus + ";",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("row %s: got %q, want %q", id, got[id], w)
		}
	}
}

func TestValidateFlagsForbiddenTerm(t *testing.T) {
	a, b := forbidden.Words()
	r := good("leak")
	r.Notes = "see " + a + "-" + b + " docs"
	got := rules(Validate(Matrix{Rows: []Row{r}}, sampleRequirements(), nil))
	if got["leak"] != RuleForbiddenTerm+";" {
		t.Fatalf("got %v", got)
	}
}

func TestUncovered(t *testing.T) {
	r := sampleRequirements()
	m := Matrix{Rows: []Row{good("A")}}
	if u := Uncovered(m, r); len(u) != 1 || u[0] != 2 {
		t.Fatalf("got %v", u)
	}
	b := good("B")
	b.Mapping.Requirements = []string{"2"}
	m.Rows = append(m.Rows, b)
	if u := Uncovered(m, r); len(u) != 0 {
		t.Fatalf("got %v", u)
	}
}

func writeTree(t *testing.T, matrix string) string {
	t.Helper()
	root := t.TempDir()
	for p, c := range map[string]string{MatrixPath: matrix, RequirementsPath: sampleReqs} {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestMainExitStatuses(t *testing.T) {
	okJSON := `{"rows":[{"id":"A","capability":"c","source":"web-app","mapping":{"requirements":["1.2"]}}]}`
	var out, errb bytes.Buffer
	if code := Main(writeTree(t, okJSON), &out, &errb); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}

	badJSON := `{"rows":[{"id":"A","capability":"c","source":"web-app","mapping":{}},{"id":"B","capability":"c","source":"web-app","mapping":{"requirements":["7"]}}]}`
	out.Reset()
	errb.Reset()
	if code := Main(writeTree(t, badJSON), &out, &errb); code != 1 {
		t.Fatalf("code %d", code)
	}
	for _, want := range []string{"A: no-mapping", "B: unresolved-requirement:7"} {
		if !strings.Contains(errb.String(), want) {
			t.Errorf("stderr missing %q: %s", want, errb.String())
		}
	}

	errb.Reset()
	if code := Main(writeTree(t, `{not json`), &out, &errb); code != 2 {
		t.Fatalf("code %d", code)
	}
}

func TestCheckResolvesTestsWithLister(t *testing.T) {
	js := `{"rows":[{"id":"A","capability":"c","source":"web-app","mapping":{"tests":["TestKnown","TestUnknown"]}}]}`
	called := 0
	fs, _, err := Check(Options{Root: writeTree(t, js), ListTests: func(string) (map[string]bool, error) {
		called++
		return map[string]bool{"TestKnown": true}, nil
	}})
	if err != nil || called != 1 {
		t.Fatalf("err=%v called=%d", err, called)
	}
	if len(fs) != 1 || fs[0].Rule != "unresolved-test:TestUnknown" {
		t.Fatalf("got %v", fs)
	}
}

// repoRoot is the repository root relative to this package directory.
const repoRoot = "../../../.."

func TestRealMatrixCoversEveryRequirement(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot, MatrixPath))
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseMatrix(data)
	if err != nil {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join(repoRoot, RequirementsPath))
	if err != nil {
		t.Fatal(err)
	}
	reqs := ParseRequirements(string(md))
	if len(reqs) < 19 {
		t.Fatalf("parsed only %d requirements", len(reqs))
	}
	if u := Uncovered(m, reqs); len(u) != 0 {
		t.Fatalf("requirements with no matrix row: %v", u)
	}
	// Every non-test rule must hold without running the test lister.
	for _, f := range Validate(m, reqs, allTests(m)) {
		t.Errorf("%s", f)
	}
}

// allTests treats every named test as present, so the structural rules can be
// checked without compiling packages.
func allTests(m Matrix) map[string]bool {
	out := map[string]bool{}
	for _, r := range m.Rows {
		for _, n := range r.Mapping.Tests {
			out[n] = true
		}
	}
	return out
}

// TestMatrixPassesCheck runs the full check, including test-name resolution
// through `go test -list`.
func TestMatrixPassesCheck(t *testing.T) {
	if testing.Short() {
		t.Skip("lists tests with the go tool")
	}
	failures, _, err := Check(Options{Root: repoRoot})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range failures {
		t.Errorf("%s", f)
	}
}
