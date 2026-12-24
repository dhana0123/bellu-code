// Package belluscan runs the bellu-scan child process for a project root and
// turns its single JSON report into the per-Kind results of bellud's scanner
// adapters (Req 32, 33). The Coordinator owns process execution and
// single-flight per root; the Adapter type is one scanners.Adapter per Kind.
//
// Study: ~/scanner-ref/notes/cli.md and output.md (report shape and exit
// codes), codescan in this tree (runner and adapter conventions).
package belluscan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/dhana0123/bellu-code/internal/scanners"
)

// SupportedMajor is the only schema major version this package reads (Req 32.9).
const SupportedMajor = 1

// ErrUnsupportedSchema means the report has a major version other than 1.
var ErrUnsupportedSchema = errors.New("belluscan: unsupported schema version")

// Report is the bellu-scan JSON output (schema bellu-scan-output-1.json).
// Fields added by a later minor version are ignored.
type Report struct {
	SchemaVersion string              `json:"schema_version"`
	Tool          Tool                `json:"tool"`
	Target        string              `json:"target"`
	Findings      []Finding           `json:"findings"`
	Suppressed    []SuppressedFinding `json:"suppressed"`
	Skipped       []SkippedFile       `json:"skipped"`
	Warnings      []Warning           `json:"warnings"`
	Engines       []EngineStatus      `json:"engines"`
	Packages      []Package           `json:"packages"`
	Dependencies  []Dependency        `json:"dependencies"`

	// mode and partial say what the run that made the report covered: partial
	// is true for diff, staged and baseline runs (see ScanOptions.Partial).
	mode    string
	partial bool
	// covers, when not nil, are the only Kinds that are complete in a stage
	// report (ScanOptions.Covers).
	covers map[scanners.Kind]bool
	// vuln is the vulnerability source of the run that made the report.
	vuln vulnRun

	// extra carries coordinator warnings (missing key, egress not enforced).
	extra []string
	// warningsTaken lets exactly one adapter emit the report-level warnings.
	warningsTaken atomic.Bool
}

// Tool identifies the scanner build.
type Tool struct {
	Name            string `json:"name"`
	Version         string `json:"version"`
	RulePackVersion string `json:"rule_pack_version"`
}

// Finding is one report finding. Details is kept raw: its shape depends on
// the Kind and is decoded by the mapper.
type Finding struct {
	Kind                string          `json:"kind"`
	RuleID              string          `json:"rule_id"`
	Title               string          `json:"title"`
	Description         string          `json:"description"`
	Severity            string          `json:"severity"`
	File                string          `json:"file"`
	StartLine           int             `json:"start_line"`
	EndLine             int             `json:"end_line"`
	Evidence            string          `json:"evidence"`
	StableID            string          `json:"stable_id"`
	EvidenceFingerprint string          `json:"evidence_fingerprint"`
	Tags                []string        `json:"tags"`
	Engines             []string        `json:"engines"`
	Resolution          string          `json:"resolution"`
	Details             json.RawMessage `json:"details"`
}

// SuppressedFinding is a Finding with the reason it was suppressed.
type SuppressedFinding struct {
	Finding
	Suppression Suppression `json:"suppression"`
}

// Suppression says where a suppression came from: inline, ignore_file or vex.
type Suppression struct {
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// SkippedFile is a file the walker did not scan.
type SkippedFile struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// Warning is a non-fatal problem.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	File    string `json:"file,omitempty"`
	RuleID  string `json:"rule_id,omitempty"`
}

// EngineStatus is one engines[] entry.
type EngineStatus struct {
	Name            string `json:"name"`
	Status          string `json:"status"` // ran, skipped, failed
	Reason          string `json:"reason,omitempty"`
	DataSource      string `json:"data_source,omitempty"`
	UnresolvedPurls uint64 `json:"unresolved_purls,omitempty"`
}

// Package is one SBOM package.
type Package struct {
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Ecosystem    string   `json:"ecosystem"`
	Purl         string   `json:"purl"`
	Relationship string   `json:"relationship"`
	SourceFile   string   `json:"source_file"`
	Licenses     []string `json:"licenses,omitempty"`
	CPE          string   `json:"cpe,omitempty"`
}

// Dependency is an edge between two package purls.
type Dependency struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Partial reports whether the run left out findings that exist. Adapters must
// not let the job close findings the report does not list.
func (r *Report) Partial() bool { return r.partial }

// PartialFor reports whether the report leaves out findings of kind: when the
// run is partial, or when it is a stage that does not cover kind. A job that
// reads a stage report for another Kind must then not close findings.
func (r *Report) PartialFor(kind scanners.Kind) bool {
	return r.partial || (r.covers != nil && !r.covers[kind])
}

// Mode is the scan mode of the run: full, incremental, diff or staged.
func (r *Report) Mode() string { return r.mode }

// Engine returns the status of the named engine.
func (r *Report) Engine(name string) (EngineStatus, bool) {
	for _, e := range r.Engines {
		if e.Name == name {
			return e, true
		}
	}
	return EngineStatus{}, false
}

// ParseReport reads one report. The major version is checked first, so a
// future major with a different shape reports ErrUnsupportedSchema rather
// than a parse error. The reader should already be size-capped.
func ParseReport(rd io.Reader) (*Report, error) {
	raw, err := io.ReadAll(rd)
	if err != nil {
		return nil, err
	}
	var head struct {
		SchemaVersion *string `json:"schema_version"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, fmt.Errorf("belluscan: unparseable report: %w", err)
	}
	if head.SchemaVersion == nil {
		return nil, errors.New("belluscan: unparseable report: schema_version missing")
	}
	major, _, _ := strings.Cut(*head.SchemaVersion, ".")
	if n, err := strconv.Atoi(major); err != nil || n != SupportedMajor {
		return nil, fmt.Errorf("%w %q (supported: %d.x)", ErrUnsupportedSchema, *head.SchemaVersion, SupportedMajor)
	}
	var rep Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, fmt.Errorf("belluscan: unparseable report: %w", err)
	}
	if rep.Tool.Name == "" || rep.Engines == nil {
		return nil, errors.New("belluscan: unparseable report: tool or engines missing")
	}
	return &rep, nil
}

// Warn adds a coordinator warning that adapters report once.
func (r *Report) Warn(msg string) { r.extra = append(r.extra, msg) }

// takeWarnings returns the report-level warnings the first time it is called
// and nothing afterwards, so one report shared by several Kind adapters writes
// each warning once.
func (r *Report) takeWarnings() []string {
	if !r.warningsTaken.CompareAndSwap(false, true) {
		return nil
	}
	return r.warningLines()
}

// warningLines lists the report-level warnings without consuming them.
func (r *Report) warningLines() []string {
	out := append([]string(nil), r.extra...)
	counts := map[string]int{}
	var order []string
	for _, w := range r.Warnings {
		if counts[w.Code] == 0 {
			order = append(order, w.Code)
		}
		counts[w.Code]++
	}
	for _, c := range order {
		out = append(out, fmt.Sprintf("bellu-scan warning %s (%d)", c, counts[c]))
	}
	if n := len(r.Skipped); n > 0 {
		out = append(out, fmt.Sprintf("bellu-scan skipped %d file(s)", n))
	}
	return out
}
