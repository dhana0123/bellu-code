package belluscan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/scanners"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

// RuleVulnAdvisory is the rule id of vulnerability findings, from the Rust
// engine and from the Go basic source alike.
const RuleVulnAdvisory = "vuln.advisory"

// GapStore persists the gaps of one asset, replacing the earlier ones.
// *vulnsource.Cache implements it.
type GapStore interface {
	ReplaceGaps(ctx context.Context, assetID string, gaps []vulnsource.GapRow) error
}

// vulnRun is what the adapter needs to know about the vuln source of a run.
type vulnRun struct {
	source  vulnsource.Kind
	basic   bool
	checker *vulnsource.Checker
}

// vulnRunFor describes the source of a run from its plan and engine params.
func (c *Coordinator) vulnRunFor(pl vulnsource.Plan, vp vulnParams) vulnRun {
	r := vulnRun{source: pl.Kind, basic: vp.Basic, checker: pl.Checker}
	if r.source == "" {
		r.source = vulnsource.KindBasic
		if vp.BSKGURL != "" {
			r.source = vulnsource.KindHosted
		}
	}
	if vp.Basic {
		r.source = vulnsource.KindBasic
	}
	return r
}

// graphGapCause maps a failed vuln engine status to a gap cause. ok is false
// when the failure is not a graph failure.
func graphGapCause(e EngineStatus) (string, bool) {
	if e.Status != "failed" {
		return "", false
	}
	r := strings.ToLower(e.Reason)
	switch {
	case strings.Contains(r, "401"), strings.Contains(r, "403"), strings.Contains(r, "unauthor"), strings.Contains(r, "forbidden"):
		return vulnsource.GapGraphUnauthorized, true
	case strings.Contains(r, "429"), strings.Contains(r, "rate limit"), strings.Contains(r, "rate_limit"), strings.Contains(r, "rate-limit"):
		return vulnsource.GapGraphRateLimited, true
	case strings.Contains(r, "timeout"), strings.Contains(r, "timed out"), strings.Contains(r, "deadline"):
		return vulnsource.GapGraphTimeout, true
	}
	return vulnsource.GapGraphUnreachable, true
}

// vulnPackages maps report packages to lookup packages. The ecosystem is the
// purl type the SBOM engine records.
func vulnPackages(in []Package) []vulnsource.Package {
	out := make([]vulnsource.Package, 0, len(in))
	for _, p := range in {
		eco := p.Ecosystem
		if eco == "" {
			if rest, ok := strings.CutPrefix(p.Purl, "pkg:"); ok {
				eco, _, _ = strings.Cut(rest, "/")
			}
		}
		out = append(out, vulnsource.Package{Ecosystem: eco, Name: p.Name, Version: p.Version, Purl: p.Purl})
	}
	return out
}

// basicFinding writes a checker finding like the engine writes one.
func basicFinding(f vulnsource.PackageFinding, file string) Finding {
	sum := sha256.Sum256([]byte(f.Package.Purl + "\x00" + f.Advisory.ID))
	d := f.Details()
	raw, _ := json.Marshal(d)
	desc := fmt.Sprintf("%s %s is affected by %s", f.Package.Name, f.Package.Version, f.Advisory.ID)
	if f.Advisory.Summary != "" {
		desc += ": " + f.Advisory.Summary
	}
	return Finding{
		Kind:        string(scanners.KindVulnerability),
		RuleID:      RuleVulnAdvisory,
		Title:       fmt.Sprintf("%s in %s %s", f.Advisory.ID, f.Package.Name, f.Package.Version),
		Description: desc,
		Severity:    vulnsource.SeverityInfo,
		File:        file,
		StartLine:   1, EndLine: 1,
		StableID: hex.EncodeToString(sum[:]),
		Tags:     []string{},
		Engines:  []string{"vuln"},
		Details:  raw,
	}
}

// withVulnSource returns f with details.vuln_source set.
func withVulnSource(f Finding, source vulnsource.Kind) Finding {
	d := map[string]json.RawMessage{}
	if len(f.Details) > 0 {
		_ = json.Unmarshal(f.Details, &d)
	}
	d["vuln_source"], _ = json.Marshal(string(source))
	f.Details, _ = json.Marshal(d)
	return f
}

// findingPurl is details.purl of an engine finding.
func findingPurl(f Finding) string {
	var d struct {
		Purl string `json:"purl"`
	}
	_ = json.Unmarshal(f.Details, &d)
	return d.Purl
}

// applyVuln writes the vulnerability findings of the run and replaces the gaps
// of the asset. A graph failure of the engine and lookup failures of the basic
// source become gaps; the scan still succeeds.
func (a *Adapter) applyVuln(ctx context.Context, t scanners.Target, rep *Report, out scanners.Sink) error {
	name := assetName(t)
	run := rep.vuln
	if run.source == "" {
		run.source = vulnsource.KindBasic
	}
	fail := func(err error) error {
		if rerr := out.ScannerError(name, a.co.sanitize(err.Error(), t.Path)); rerr != nil {
			return errors.Join(err, rerr)
		}
		return err
	}
	var (
		list []Finding
		sup  []SuppressedFinding
		gaps []vulnsource.Gap
	)
	pkgs := vulnPackages(rep.Packages)
	if run.basic {
		// The vuln engine does not run; the SBOM engine feeds the packages.
		e, ok := rep.Engine(EngineSBOM)
		if !ok {
			return fail(fmt.Errorf("%w: %v", scanners.ErrTargetUnreachable, ErrKindNotRun{Kind: a.kind}))
		}
		if why, bad := (Slice{Engines: []EngineStatus{e}}).Incomplete(); bad {
			return fail(fmt.Errorf("belluscan: %s scan incomplete: %s", a.kind, why))
		}
		if run.checker == nil {
			return fail(errors.New("belluscan: basic vulnerability source has no checker"))
		}
		oc := run.checker.Check(ctx, pkgs)
		file := map[string]string{}
		for _, p := range rep.Packages {
			file[p.Purl] = p.SourceFile
		}
		for _, f := range oc.Findings {
			list = append(list, basicFinding(f, file[f.Package.Purl]))
		}
		gaps = oc.Gaps
	} else {
		s, err := rep.SliceKind(a.kind)
		if err != nil {
			var nr ErrKindNotRun
			if errors.As(err, &nr) {
				err = fmt.Errorf("%w: %v", scanners.ErrTargetUnreachable, err)
			}
			return fail(err)
		}
		cause := ""
		for _, e := range s.Engines {
			if c, ok := graphGapCause(e); ok && e.Name == EngineVuln {
				cause = c
			}
		}
		if why, bad := s.Incomplete(); bad && cause == "" {
			return fail(fmt.Errorf("belluscan: %s scan incomplete: %s", a.kind, why))
		}
		for _, e := range s.Engines {
			if e.Name == EngineVuln && e.UnresolvedPurls > 0 {
				if err := out.ScannerError(name, fmt.Sprintf("warning: %d package(s) could not be resolved by any advisory source", e.UnresolvedPurls)); err != nil {
					return err
				}
			}
		}
		list, sup = s.Findings, s.Suppressed
		if cause != "" {
			have := map[string]bool{}
			for _, f := range list {
				have[findingPurl(f)] = true
			}
			for _, f := range sup {
				have[findingPurl(f.Finding)] = true
			}
			for _, p := range pkgs {
				if !have[p.Purl] {
					gaps = append(gaps, vulnsource.Gap{Package: p, Cause: cause})
				}
			}
		}
	}
	for i := range list {
		list[i] = withVulnSource(list[i], run.source)
	}
	sup = append([]SuppressedFinding(nil), sup...)
	for i := range sup {
		sup[i].Finding = withVulnSource(sup[i].Finding, run.source)
	}
	fs := MapFindings(Slice{Kind: a.kind, Findings: list, Suppressed: sup}, MapOptions{
		AssetID: t.ID, ToolVersion: rep.Tool.Version, RulePackVersion: rep.Tool.RulePackVersion, Now: a.o.Now().UTC(),
	})
	if len(fs) > 0 {
		if err := out.Findings(fs); err != nil {
			return err
		}
	}
	for _, f := range fs {
		out.Seen(f.ID)
	}
	if !rep.PartialFor(scanners.KindVulnerability) && a.o.Gaps != nil {
		if err := a.o.Gaps.ReplaceGaps(ctx, t.ID, gapRows(gaps, run.source, t.ID, a.o.Now().UnixMilli())); err != nil {
			if rerr := out.ScannerError(name, "warning: could not store lookup gaps: "+a.co.sanitize(err.Error(), t.Path)); rerr != nil {
				return rerr
			}
		}
	}
	if len(gaps) > 0 {
		// Packages without an answer must not close their earlier findings.
		a.setPartial(t.ID, true)
		return out.ScannerError(name, fmt.Sprintf("warning: %d packages could not be checked", len(gaps)))
	}
	return nil
}

func gapRows(gaps []vulnsource.Gap, source vulnsource.Kind, assetID string, now int64) []vulnsource.GapRow {
	rows := make([]vulnsource.GapRow, 0, len(gaps))
	seen := map[string]bool{}
	for _, g := range gaps {
		if seen[g.Package.Purl] {
			continue
		}
		seen[g.Package.Purl] = true
		rows = append(rows, vulnsource.GapRow{
			AssetID: assetID, Purl: g.Package.Purl, Ecosystem: g.Package.Ecosystem, Name: g.Package.Name,
			Version: g.Package.Version, Cause: g.Cause, Source: string(source), ObservedAt: now,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Purl < rows[j].Purl })
	return rows
}
