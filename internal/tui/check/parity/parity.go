package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/tui/check/forbidden"
)

// Paths of the matrix and the requirements document, relative to the repository root.
const (
	MatrixPath       = "internal/tui/parity/matrix.json"
	RequirementsPath = ".kiro/specs/bellu-code-tui/requirements.md"
)

// Rule names printed next to a failing row id.
const (
	RuleEmptyID           = "empty-id"
	RuleDuplicateID       = "duplicate-id"
	RuleEmptyCapability   = "empty-capability"
	RuleInvalidSource     = "invalid-source"
	RuleNoMapping         = "no-mapping"
	RuleExclusionLength   = "exclusion-length"
	RuleInvalidStatus     = "invalid-status"
	RuleForbiddenTerm     = "forbidden-term"
	rulePrefixUnresolvedR = "unresolved-requirement:"
	rulePrefixUnresolvedT = "unresolved-test:"
)

// Allowed values.
const (
	SourceReferenceTUI = "reference-tui"
	SourceWebApp       = "web-app"

	MinExclusion = 20
	MaxExclusion = 500
)

var validStatus = map[string]bool{"same": true, "partial": true, "missing": true, "different": true}

// Mapping links a row to what covers it: requirement numbers, automated test
// names, or a written exclusion.
type Mapping struct {
	Requirements []string `json:"requirements"`
	Tests        []string `json:"tests"`
	Exclusion    string   `json:"exclusion"`
}

// Row is one capability in the Parity_Matrix. Status, Notes, Area and Gap
// describe the current Bellu implementation and are informational; Status is
// validated only when present.
type Row struct {
	ID         string  `json:"id"`
	Area       string  `json:"area,omitempty"`
	Capability string  `json:"capability"`
	Source     string  `json:"source"`
	Mapping    Mapping `json:"mapping"`
	Status     string  `json:"status,omitempty"`
	Notes      string  `json:"notes,omitempty"`
	Gap        string  `json:"gap,omitempty"`
}

// Matrix is the matrix document.
type Matrix struct {
	Version int   `json:"version,omitempty"`
	Rows    []Row `json:"rows"`
}

// Failure names a failing row and the rule it broke.
type Failure struct {
	RowID string
	Rule  string
}

func (f Failure) String() string { return f.RowID + ": " + f.Rule }

// Requirements holds, for each requirement number, how many acceptance
// criteria it has.
type Requirements map[int]int

var (
	reHeading   = regexp.MustCompile(`^### Requirement (\d+):`)
	reCriterion = regexp.MustCompile(`^(\d+)\. `)
	reRef       = regexp.MustCompile(`^(\d+)(?:\.(\d+))?$`)
	reTestName  = regexp.MustCompile(`^(?:Test|Benchmark|Fuzz|Example)\w*$`)
)

// ParseRequirements reads the requirement numbers and criterion counts from
// the requirements markdown. A criterion is a top-level numbered list item
// under the "Acceptance Criteria" heading of a requirement.
func ParseRequirements(md string) Requirements {
	reqs := Requirements{}
	cur, inCrit := 0, false
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := reHeading.FindStringSubmatch(line); m != nil {
			cur, _ = strconv.Atoi(m[1])
			reqs[cur] = 0
			inCrit = false
			continue
		}
		if strings.HasPrefix(line, "### ") || strings.HasPrefix(line, "## ") {
			cur, inCrit = 0, false
			continue
		}
		if cur == 0 {
			continue
		}
		if strings.HasPrefix(line, "#### Acceptance Criteria") {
			inCrit = true
			continue
		}
		if inCrit && reCriterion.MatchString(line) {
			reqs[cur]++
		}
	}
	return reqs
}

// Resolves reports whether ref ("N" or "N.M") names an existing requirement
// or acceptance criterion.
func (r Requirements) Resolves(ref string) bool {
	m := reRef.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return false
	}
	n, _ := strconv.Atoi(m[1])
	count, ok := r[n]
	if !ok {
		return false
	}
	if m[2] == "" {
		return true
	}
	k, err := strconv.Atoi(m[2])
	return err == nil && k >= 1 && k <= count
}

// Uncovered returns the requirement numbers that no row references, either as
// "N" or as "N.M".
func Uncovered(m Matrix, reqs Requirements) []int {
	seen := map[int]bool{}
	for _, row := range m.Rows {
		for _, ref := range row.Mapping.Requirements {
			if mm := reRef.FindStringSubmatch(strings.TrimSpace(ref)); mm != nil {
				n, _ := strconv.Atoi(mm[1])
				seen[n] = true
			}
		}
	}
	var out []int
	for n := range reqs {
		if !seen[n] {
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

// Validate checks every row of the matrix. tests is the set of automated test
// names; it is consulted only when a row names tests, and may be nil when no
// row does. Failures are returned in row order, each rule once per row.
func Validate(m Matrix, reqs Requirements, tests map[string]bool) []Failure {
	var out []Failure
	add := func(id, rule string) { out = append(out, Failure{RowID: id, Rule: rule}) }

	count := map[string]int{}
	for _, r := range m.Rows {
		count[r.ID]++
	}
	dupReported := map[string]bool{}

	for _, r := range m.Rows {
		id := r.ID
		if strings.TrimSpace(id) == "" {
			add("(empty)", RuleEmptyID)
		} else if count[id] > 1 && !dupReported[id] {
			dupReported[id] = true
			add(id, RuleDuplicateID)
		}
		if strings.TrimSpace(r.Capability) == "" {
			add(id, RuleEmptyCapability)
		}
		if r.Source != SourceReferenceTUI && r.Source != SourceWebApp {
			add(id, RuleInvalidSource)
		}
		if r.Status != "" && !validStatus[r.Status] {
			add(id, RuleInvalidStatus)
		}

		excl := strings.TrimSpace(r.Mapping.Exclusion)
		hasReq, hasTest := len(r.Mapping.Requirements) > 0, len(r.Mapping.Tests) > 0
		if !hasReq && !hasTest && excl == "" {
			add(id, RuleNoMapping)
		}
		if excl != "" {
			if n := utf8.RuneCountInString(excl); n < MinExclusion || n > MaxExclusion {
				add(id, RuleExclusionLength)
			}
		}
		for _, ref := range r.Mapping.Requirements {
			if !reqs.Resolves(ref) {
				add(id, rulePrefixUnresolvedR+ref)
			}
		}
		for _, name := range r.Mapping.Tests {
			if !tests[name] {
				add(id, rulePrefixUnresolvedT+name)
			}
		}
		if hasForbidden(r) {
			add(id, RuleForbiddenTerm)
		}
	}
	return out
}

func hasForbidden(r Row) bool {
	b, err := json.Marshal(r)
	if err != nil {
		return false
	}
	hits, err := forbidden.ScanReader(bytes.NewReader(b))
	return err == nil && len(hits) > 0
}

// NeedsTests reports whether any row names an automated test.
func NeedsTests(m Matrix) bool {
	for _, r := range m.Rows {
		if len(r.Mapping.Tests) > 0 {
			return true
		}
	}
	return false
}

// ParseMatrix decodes matrix JSON. Unknown fields are ignored.
func ParseMatrix(data []byte) (Matrix, error) {
	var m Matrix
	if err := json.Unmarshal(data, &m); err != nil {
		return Matrix{}, fmt.Errorf("parse matrix: %w", err)
	}
	return m, nil
}

// ListTests returns the names of the automated tests in the TUI packages, as
// listed by `go test -list`.
func ListTests(root string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-list", ".*", "./internal/tui/...", "./cmd/bellu/...")
	cmd.Dir = root
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	runErr := cmd.Run()
	names := map[string]bool{}
	for _, line := range strings.Split(stdout.String(), "\n") {
		line = strings.TrimSpace(line)
		if reTestName.MatchString(line) {
			names[line] = true
		}
	}
	if runErr != nil && len(names) == 0 {
		return nil, fmt.Errorf("go test -list: %w", runErr)
	}
	return names, nil
}

// Options configures Check. Zero values use the repository defaults.
type Options struct {
	Root      string
	Matrix    string                                     // path relative to Root
	Reqs      string                                     // path relative to Root
	ListTests func(root string) (map[string]bool, error) // defaults to ListTests
}

// Check loads the matrix and the requirements and validates every row.
func Check(opts Options) ([]Failure, Matrix, error) {
	if opts.Root == "" {
		opts.Root = "."
	}
	if opts.Matrix == "" {
		opts.Matrix = MatrixPath
	}
	if opts.Reqs == "" {
		opts.Reqs = RequirementsPath
	}
	if opts.ListTests == nil {
		opts.ListTests = ListTests
	}
	data, err := os.ReadFile(filepath.Join(opts.Root, opts.Matrix))
	if err != nil {
		return nil, Matrix{}, fmt.Errorf("read matrix: %w", err)
	}
	m, err := ParseMatrix(data)
	if err != nil {
		return nil, Matrix{}, err
	}
	md, err := os.ReadFile(filepath.Join(opts.Root, opts.Reqs))
	if err != nil {
		return nil, m, fmt.Errorf("read requirements: %w", err)
	}
	reqs := ParseRequirements(string(md))
	var tests map[string]bool
	if NeedsTests(m) {
		tests, err = opts.ListTests(opts.Root)
		if err != nil {
			return nil, m, err
		}
	}
	failures := Validate(m, reqs, tests)
	failures = append(failures, CheckActions()...)
	// The matrix file itself is in the TUI_Scope; scan the raw bytes as well so
	// a match outside any row (an unknown field) is caught.
	if hits, err := forbidden.ScanReader(bytes.NewReader(data)); err == nil && len(hits) > 0 {
		already := false
		for _, f := range failures {
			if f.Rule == RuleForbiddenTerm {
				already = true
				break
			}
		}
		if !already {
			failures = append(failures, Failure{RowID: "(file)", Rule: RuleForbiddenTerm})
		}
	}
	return failures, m, nil
}

// Main runs the parity check for the repository at root, prints failures to
// stderr and a summary to stdout, and returns the process exit status: 0 when
// every row passes, 1 when any row fails, 2 when the check cannot run.
func Main(root string, stdout, stderr io.Writer) int {
	failures, m, err := Check(Options{Root: root})
	if err != nil {
		fmt.Fprintln(stderr, "tuicheck parity:", err)
		return 2
	}
	for _, f := range failures {
		fmt.Fprintln(stderr, f)
	}
	if len(failures) > 0 {
		fmt.Fprintf(stderr, "parity check failed: %d failure(s) in %d row(s)\n", len(failures), len(m.Rows))
		return 1
	}
	fmt.Fprintf(stdout, "parity check passed: %d rows\n", len(m.Rows))
	return 0
}
