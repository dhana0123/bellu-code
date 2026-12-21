package belluscan

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/dhana0123/bellu-code/internal/scanners"
	"github.com/dhana0123/bellu-code/internal/scanners/sandbox"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
	"pgregory.net/rapid"
)

// p8Spy fails the test on any outbound request made through the default
// transport and counts requests aimed at an OSV endpoint.
type p8Spy struct {
	t    *testing.T
	osv  atomic.Int64
	call atomic.Int64
}

func (s *p8Spy) RoundTrip(r *http.Request) (*http.Response, error) {
	s.call.Add(1)
	if r.URL.Hostname() == sandbox.OSVHost || r.URL.Hostname() == "api.osv.dev" {
		s.osv.Add(1)
	}
	s.t.Errorf("unexpected HTTP request from Go: %s", r.URL)
	return nil, fmt.Errorf("p8 spy: request blocked")
}

// p8Reason builds a failure reason of one of the classes the engine reports,
// with the cause the Go side must map it to.
func p8Reason(t *rapid.T) (string, string) {
	switch rapid.IntRange(0, 5).Draw(t, "class") {
	case 0:
		return fmt.Sprintf("graph returned http %d", rapid.SampledFrom([]int{401, 403}).Draw(t, "code")), vulnsource.GapGraphUnauthorized
	case 1:
		return "graph returned http 429 too many requests", vulnsource.GapGraphRateLimited
	case 2:
		return rapid.SampledFrom([]string{"request timed out", "context deadline exceeded", "graph timeout"}).Draw(t, "to"), vulnsource.GapGraphTimeout
	case 3:
		return "connection refused", vulnsource.GapGraphUnreachable
	case 4:
		return fmt.Sprintf("graph returned http %d", rapid.SampledFrom([]int{500, 502, 503}).Draw(t, "code")), vulnsource.GapGraphUnreachable
	default:
		return "dial tcp: no such host", vulnsource.GapGraphUnreachable
	}
}

// Feature: onboarding-and-vuln-sources, Property 8: A failing full source never falls back to OSV
//
// **Validates: Requirements 8.4**
func TestFullSourceFailurePropertyNeverFallsBackToOSV(t *testing.T) {
	spy := &p8Spy{t: t}
	old := http.DefaultTransport
	http.DefaultTransport = spy
	defer func() { http.DefaultTransport = old }()

	static := Options{BSKGURL: "https://static.example", DisableOSVFallback: false}
	a := adapterFor(t, scanners.KindVulnerability, AdapterOptions{})

	rapid.Check(t, func(rt *rapid.T) {
		kind := rapid.SampledFrom([]vulnsource.Kind{vulnsource.KindHosted, vulnsource.KindSelfHosted}).Draw(rt, "kind")
		reason, wantCause := p8Reason(rt)
		n := rapid.IntRange(0, 12).Draw(rt, "n")
		pkgs := make([]Package, n)
		var findings []Finding
		withFinding := map[string]bool{}
		for i := range pkgs {
			name := fmt.Sprintf("pkg%d", i)
			purl := fmt.Sprintf("pkg:pypi/%s@1.%d.0", name, i)
			pkgs[i] = Package{Name: name, Version: fmt.Sprintf("1.%d.0", i), Ecosystem: "pypi", Purl: purl, SourceFile: "requirements.txt"}
			if rapid.Bool().Draw(rt, "has finding") {
				withFinding[purl] = true
				findings = append(findings, Finding{
					Kind: string(scanners.KindVulnerability), RuleID: RuleVulnAdvisory,
					Title: "ADV-" + name, Description: "d", Severity: "high", File: "requirements.txt",
					StartLine: 1, EndLine: 1, StableID: fmt.Sprintf("p8-stable-%d", i),
					Tags: []string{}, Engines: []string{"vuln"},
					Details: []byte(fmt.Sprintf(`{"advisory_id":"ADV-%s","purl":%q,"type":"vulnerability"}`, name, purl)),
				})
			}
		}

		// (a) engine options and sandbox allow-list.
		plan := vulnsource.Plan{Kind: kind, Engine: &vulnsource.EngineParams{
			BSKGURL: "https://graph.example", Key: func() string { return "k" }, NoOSVFallback: true, CacheKey: string(kind)}}
		vp := resolveVulnParams(static, plan)
		if !vp.NoOSVFallback || vp.Basic || vp.BSKGURL != "https://graph.example" {
			rt.Fatalf("engine params = %+v", vp)
		}
		if slices.Contains(sandbox.AllowList(vp.BSKGURL, !vp.NoOSVFallback), sandbox.OSVHost) {
			rt.Fatalf("allow-list contains OSV for %s", kind)
		}

		// (c) the failed engine run is applied.
		rep := &Report{
			Tool: Tool{Version: "0.1.0"},
			Engines: []EngineStatus{
				{Name: EngineSBOM, Status: "ran"},
				{Name: EngineVuln, Status: "failed", Reason: reason},
			},
			Packages: pkgs,
			Findings: findings,
			vuln:     vulnRun{source: kind},
		}
		gaps := &gapRec{}
		a.o.Gaps = gaps
		sink := &recSink{}
		if err := a.Apply(context.Background(), scanners.Target{Type: scanners.TargetRepository, ID: "repo-p8", Path: t.TempDir()}, rep, sink); err != nil {
			rt.Fatalf("scan must succeed: %v", err)
		}
		if gaps.calls != 1 {
			rt.Fatalf("ReplaceGaps calls = %d", gaps.calls)
		}
		got := map[string]string{}
		for _, g := range gaps.rows {
			if g.Cause != wantCause || g.Source != string(kind) || g.AssetID != "repo-p8" {
				rt.Fatalf("gap %+v, want cause %s source %s", g, wantCause, kind)
			}
			got[g.Purl] = g.Cause
		}
		for _, p := range pkgs {
			_, isGap := got[p.Purl]
			if withFinding[p.Purl] == isGap {
				rt.Fatalf("%s: finding=%v gap=%v", p.Purl, withFinding[p.Purl], isGap)
			}
		}
		if len(got) != n-len(withFinding) || len(sink.findings) != len(withFinding) {
			rt.Fatalf("gaps=%d findings=%d, want %d/%d", len(got), len(sink.findings), n-len(withFinding), len(withFinding))
		}

		// (b) nothing went out from Go.
		if spy.osv.Load() != 0 || spy.call.Load() != 0 {
			rt.Fatalf("requests: osv=%d total=%d", spy.osv.Load(), spy.call.Load())
		}
	})
}
