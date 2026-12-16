package belluscan

import (
	"fmt"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/scanners"
)

// Engine names as they appear in --engines and in findings[].engines.
const (
	EngineSecrets = "secrets"
	EngineSBOM    = "sbom"
	EngineVuln    = "vuln"
	EngineIaC     = "iac"
	EngineCode    = "code"
	EngineCrypto  = "crypto"
	EngineAI      = "ai"
)

// kindEngines maps each bellud Kind to the engines whose output it carries.
// A Kind is sliced out of the report by the Kind of each finding; the engines
// decide which engine statuses make that slice complete or failed.
//
// The `ai` engine emits Kinds code (hugging-face and prompt rules),
// misconfiguration (pickle and agent config) and ai_inventory, and `crypto`
// emits Kind code, so those engines are listed under every Kind they feed.
// Without that, slicing would drop their findings (follow-up of tasks 14.1 and
// 14.3). `secrets` also emits data_classification and `iac` also emits posture.
var kindEngines = map[scanners.Kind][]string{
	scanners.KindSBOM:               {EngineSBOM},
	scanners.KindVulnerability:      {EngineVuln},
	scanners.KindMisconfiguration:   {EngineIaC, EngineAI},
	scanners.KindSecret:             {EngineSecrets},
	scanners.KindPosture:            {EngineIaC},
	scanners.KindDataClassification: {EngineSecrets},
	scanners.KindAIInventory:        {EngineAI},
	scanners.KindCode:               {EngineCode, EngineCrypto, EngineAI},
}

// EnginesFor returns the engines that feed kind. The result is a copy.
func EnginesFor(kind scanners.Kind) []string {
	return append([]string(nil), kindEngines[kind]...)
}

// EnginesForKinds returns the sorted union of the engines of kinds, for the
// --engines argument.
func EnginesForKinds(kinds []scanners.Kind) []string {
	set := map[string]bool{}
	for _, k := range kinds {
		for _, e := range kindEngines[k] {
			set[e] = true
		}
	}
	out := make([]string, 0, len(set))
	for e := range set {
		out = append(out, e)
	}
	sort.Strings(out)
	return out
}

// selectEngines returns the engines of want that are in enabled, sorted and
// without duplicates. An engine that is not in enabled is an error, so a
// request never widens what bellud runs.
func selectEngines(enabled, want []string) ([]string, error) {
	on := map[string]bool{}
	for _, e := range enabled {
		on[e] = true
	}
	set := map[string]bool{}
	for _, e := range want {
		if !on[e] {
			return nil, fmt.Errorf("engine %q is not enabled", e)
		}
		set[e] = true
	}
	out := make([]string, 0, len(set))
	for e := range set {
		out = append(out, e)
	}
	sort.Strings(out)
	return out, nil
}

// KindsWithEngines returns the Kinds of kinds that at least one of engines
// feeds, in the order of kinds.
func KindsWithEngines(kinds []scanners.Kind, engines []string) []scanners.Kind {
	set := map[string]bool{}
	for _, e := range engines {
		set[e] = true
	}
	var out []scanners.Kind
	for _, k := range kinds {
		for _, e := range kindEngines[k] {
			if set[e] {
				out = append(out, k)
				break
			}
		}
	}
	return out
}

// Slice is the part of a Report that belongs to one bellud Kind.
type Slice struct {
	Kind       scanners.Kind
	Findings   []Finding
	Suppressed []SuppressedFinding
	// Engines are the statuses of the engines of this Kind that took part in
	// the run, in report order.
	Engines []EngineStatus
	// Packages and Dependencies are set for Kind sbom only.
	Packages     []Package
	Dependencies []Dependency
}

// ErrKindNotRun means no engine of the Kind was part of the report.
type ErrKindNotRun struct{ Kind scanners.Kind }

func (e ErrKindNotRun) Error() string {
	return fmt.Sprintf("belluscan: no engine for kind %q ran in this scan", e.Kind)
}

// SliceKind extracts the findings of kind from the report. Findings are taken
// by their Kind, so a finding is never lost because its engine appears under
// several Kinds, and each finding goes to exactly one Kind.
func (r *Report) SliceKind(kind scanners.Kind) (Slice, error) {
	want, ok := kindEngines[kind]
	if !ok {
		return Slice{}, fmt.Errorf("belluscan: unknown kind %q", kind)
	}
	s := Slice{Kind: kind}
	for _, name := range want {
		if e, ok := r.Engine(name); ok {
			s.Engines = append(s.Engines, e)
		}
	}
	if len(s.Engines) == 0 {
		return Slice{}, ErrKindNotRun{Kind: kind}
	}
	for _, f := range r.Findings {
		if f.Kind == string(kind) {
			s.Findings = append(s.Findings, f)
		}
	}
	for _, f := range r.Suppressed {
		if f.Kind == string(kind) {
			s.Suppressed = append(s.Suppressed, f)
		}
	}
	if kind == scanners.KindSBOM {
		s.Packages, s.Dependencies = r.Packages, r.Dependencies
	}
	return s, nil
}

// Incomplete returns a reason when any engine of the slice did not run to
// completion. Findings of an incomplete slice may be partial, so the adapter
// must fail the job and keep earlier findings instead of resolving them.
func (s Slice) Incomplete() (string, bool) {
	var parts []string
	for _, e := range s.Engines {
		if e.Status == "ran" {
			continue
		}
		p := e.Name + " " + e.Status
		if e.Reason != "" {
			p += ": " + e.Reason
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "; "), true
}

// SliceAll slices every Kind in kinds that has an engine in the report. Kinds
// with no engine in the report are left out.
func (r *Report) SliceAll(kinds []scanners.Kind) map[scanners.Kind]Slice {
	out := map[scanners.Kind]Slice{}
	for _, k := range kinds {
		if s, err := r.SliceKind(k); err == nil {
			out[k] = s
		}
	}
	return out
}
