package belluscan

import (
	"context"
	"sort"

	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

// vulnParams are the vuln-related settings of one run.
type vulnParams struct {
	BSKGURL       string
	Key           func() string
	NoOSVFallback bool
	CacheKey      string // "" keeps the shared per-root cache home
	// Basic means the Rust vuln engine is not used; Go looks packages up.
	Basic bool
}

// planFor reads the plan of this run, or the zero Plan without VulnPlan.
func (c *Coordinator) planFor(ctx context.Context) vulnsource.Plan {
	if c.o.VulnPlan == nil {
		return vulnsource.Plan{}
	}
	return c.o.VulnPlan(ctx)
}

// resolveVulnParams maps a plan to the engine settings. A zero Kind keeps the
// static Options. basic, or a full source without engine parameters, sends no
// URL, no key and never reaches OSV from the child.
func resolveVulnParams(o Options, pl vulnsource.Plan) vulnParams {
	switch pl.Kind {
	case "":
		return vulnParams{BSKGURL: o.BSKGURL, Key: o.BSKGKey, NoOSVFallback: o.DisableOSVFallback}
	case vulnsource.KindHosted, vulnsource.KindSelfHosted:
		if pl.Engine != nil {
			return vulnParams{BSKGURL: pl.Engine.BSKGURL, Key: pl.Engine.Key, NoOSVFallback: true, CacheKey: pl.Engine.CacheKey}
		}
	}
	return vulnParams{NoOSVFallback: true, Basic: true}
}

// engines drops the vuln engine for basic runs and makes sure the SBOM engine
// runs instead, so report.Packages is filled for the Go lookup. Order stays
// sorted.
func (v vulnParams) engines(in []string) []string {
	if !v.Basic {
		return in
	}
	hasVuln, hasSBOM := false, false
	out := make([]string, 0, len(in)+1)
	for _, e := range in {
		switch e {
		case EngineVuln:
			hasVuln = true
			continue
		case EngineSBOM:
			hasSBOM = true
		}
		out = append(out, e)
	}
	if hasVuln && !hasSBOM {
		out = append(out, EngineSBOM)
		sort.Strings(out)
	}
	return out
}
