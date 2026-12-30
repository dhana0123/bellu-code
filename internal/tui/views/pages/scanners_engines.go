package pages

import (
	"strconv"

	"github.com/dhana0123/bellu-code/internal/tui/api"
)

// The bellu-scan engines of the project engine picker, as the Web_App lists
// them (scanners/engine-logic.ts and engines.tsx).

// scanEngines are the engines in picker order; code analysis is the slowest
// and comes last.
var scanEngines = []string{"secrets", "iac", "crypto", "vuln", "sbom", "ai", "code"}

// engineName and engineDesc are the label and the line under it.
var engineName = map[string]string{
	"secrets": "Secrets", "iac": "Infrastructure as code", "crypto": "Cryptography", "vuln": "Vulnerabilities",
	"sbom": "SBOM", "ai": "AI", "code": "Code analysis",
}

var engineDesc = map[string]string{
	"secrets": "API keys, tokens and passwords in files and git history.",
	"iac":     "Misconfigurations in Terraform, Kubernetes, Docker and cloud templates.",
	"crypto":  "Weak algorithms, keys and certificates.",
	"vuln":    "Known CVEs in the project's dependencies.",
	"sbom":    "Inventory of packages and their licenses.",
	"ai":      "Models, prompts and agent configuration.",
	"code":    "Data-flow analysis (SAST) of the source code. Runs last.",
}

// engineMS are rough durations; the API reports no per-engine time.
var engineMS = map[string]int{"secrets": 5000, "iac": 3000, "crypto": 2000, "vuln": 40000, "sbom": 20000, "ai": 5000, "code": 120000}

// codeColdMS is the estimate of code analysis before it ever ran.
const codeColdMS = 24 * 60000

// kindEngines are the engines that feed each scanner kind.
var kindEngines = map[string][]string{
	"sbom": {"sbom"}, "vulnerability": {"vuln"}, "misconfiguration": {"iac", "ai"}, "secret": {"secrets"},
	"posture": {"iac"}, "data_classification": {"secrets"}, "ai_inventory": {"ai"}, "code": {"code", "crypto", "ai"},
}

// availableEngines are the engines that can run, in picker order: those of
// the bellu-scan scanners, none when bellu-scan is not available, every
// engine when the Core lists no scanner.
func availableEngines(page api.ScannerPage, _ bool) []string {
	if page.BelluScan != nil && !page.BelluScan.Available {
		return nil
	}
	have := map[string]bool{}
	for _, s := range page.Items {
		if s.Name != "bellu-scan" {
			continue
		}
		for _, e := range kindEngines[s.Kind] {
			have[e] = true
		}
	}
	var out []string
	for _, e := range scanEngines {
		if have[e] || len(have) == 0 {
			out = append(out, e)
		}
	}
	return out
}

// estimateMS is the estimate of one engine for a project.
func estimateMS(engine string, r api.ScanRoot) int {
	if engine == "code" {
		for _, e := range r.Engines {
			if e.Name == "code" && e.Status == "ran" {
				return engineMS[engine]
			}
		}
		return codeColdMS
	}
	return engineMS[engine]
}

// formatMS is an estimate such as `~5 s` or `~2 min`.
func formatMS(ms int) string {
	if ms < 60000 {
		return "~" + strconv.Itoa(max(1, (ms+500)/1000)) + " s"
	}
	return "~" + strconv.Itoa((ms+30000)/60000) + " min"
}

// selected are the checked engines of a project: its choice within what can
// run, every engine that can run when it has none.
func (v *Scanners) selected(path string, avail []string) []string {
	c, ok := v.choice[path]
	if !ok {
		return avail
	}
	var out []string
	for _, e := range avail {
		for _, x := range c {
			if x == e {
				out = append(out, e)
			}
		}
	}
	return out
}

// toggleEngine checks or unchecks one engine of a project.
func (v *Scanners) toggleEngine(path, engine string) {
	avail := availableEngines(v.data.Scanners, v.data.Roots.Available)
	cur := v.selected(path, avail)
	var next []string
	found := false
	for _, e := range cur {
		if e == engine {
			found = true
			continue
		}
		next = append(next, e)
	}
	if !found {
		next = nil
		for _, e := range avail {
			if e == engine || contains(cur, e) {
				next = append(next, e)
			}
		}
	}
	v.choice[path] = next
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// engineRunState is the state of an engine in the running (or last) scan of
// a project: from the live stream while it runs, else from the root.
func (v *Scanners) engineRunState(r api.ScanRoot, engine string) string {
	if p := v.prog[r.Path]; p != nil && !p.LogOnly && !p.Done {
		if s, ok := p.Engines[engine]; ok {
			return s
		}
		return ""
	}
	return ""
}
