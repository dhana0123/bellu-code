package belluscan

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/scanners"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
	"github.com/dhana0123/bellu-code/internal/vulnsource/osv"
)

type fakeOSV struct{ results []osv.QueryResult }

func (f fakeOSV) QueryBatch(_ context.Context, qs []osv.Query) ([]osv.QueryResult, error) {
	out := make([]osv.QueryResult, len(qs))
	copy(out, f.results)
	return out, nil
}
func (f fakeOSV) GetVulns(context.Context, []string) (map[string]osv.Vuln, map[string]error, error) {
	return map[string]osv.Vuln{"GHSA-1": {ID: "GHSA-1", Summary: "bad", Aliases: []string{"CVE-1"}}}, nil, nil
}

type gapRec struct {
	asset string
	rows  []vulnsource.GapRow
	calls int
}

func (g *gapRec) ReplaceGaps(_ context.Context, asset string, rows []vulnsource.GapRow) error {
	g.asset, g.rows = asset, rows
	g.calls++
	return nil
}

func vulnTarget(t *testing.T) scanners.Target {
	return scanners.Target{Type: scanners.TargetRepository, ID: "repo-1", Path: t.TempDir()}
}

func detailsOf(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func basicReport() *Report {
	return &Report{
		Tool:    Tool{Version: "0.1.0"},
		Engines: []EngineStatus{{Name: EngineSBOM, Status: "ran"}},
		Packages: []Package{
			{Name: "openai", Version: "1.0.0", Ecosystem: "pypi", Purl: "pkg:pypi/openai@1.0.0", SourceFile: "requirements.txt"},
			{Name: "httpx", Version: "0.27.0", Ecosystem: "pypi", Purl: "pkg:pypi/httpx@0.27.0", SourceFile: "requirements.txt"},
		},
		vuln: vulnRun{source: vulnsource.KindBasic, basic: true},
	}
}

func TestBasicPathEmitsFindingsAndGapsWithoutFailing(t *testing.T) {
	rep := basicReport()
	rep.vuln.checker = vulnsource.NewChecker(vulnsource.CheckerDeps{
		OSV: fakeOSV{results: []osv.QueryResult{
			{IDs: []string{"GHSA-1"}},
			{Err: &osv.Error{Cause: osv.CauseTimeout, Err: errors.New("x")}},
		}},
		Now: func() time.Time { return time.Unix(1700000000, 0) },
	})
	gaps := &gapRec{}
	a := adapterFor(t, scanners.KindVulnerability, AdapterOptions{Gaps: gaps})
	tg := vulnTarget(t)
	sink := &recSink{}
	if err := a.Apply(context.Background(), tg, rep, sink); err != nil {
		t.Fatalf("scan failed: %v", err)
	}
	if len(sink.findings) != 1 || sink.findings[0].RuleID != RuleVulnAdvisory {
		t.Fatalf("findings = %+v", sink.findings)
	}
	d := detailsOf(t, sink.findings[0].Details)
	if d["vuln_source"] != "basic" || d["risk"] != "unrated" || d["advisory_id"] != "GHSA-1" || d["purl"] != "pkg:pypi/openai@1.0.0" {
		t.Fatalf("details = %v", d)
	}
	if gaps.asset != "repo-1" || len(gaps.rows) != 1 || gaps.rows[0].Purl != "pkg:pypi/httpx@0.27.0" || gaps.rows[0].Cause == "" || gaps.rows[0].Source != "basic" {
		t.Fatalf("gaps = %+v", gaps)
	}
	found := false
	for _, e := range sink.errs {
		found = found || e == "warning: 1 packages could not be checked"
	}
	if !found {
		t.Fatalf("errs = %v", sink.errs)
	}
	if !a.Partial(tg) {
		t.Fatal("run with gaps must not resolve earlier findings")
	}
}

func TestBasicPathFailsWhenSBOMEngineFailed(t *testing.T) {
	rep := basicReport()
	rep.Engines = []EngineStatus{{Name: EngineSBOM, Status: "failed", Reason: "boom"}}
	rep.vuln.checker = vulnsource.NewChecker(vulnsource.CheckerDeps{OSV: fakeOSV{}})
	a := adapterFor(t, scanners.KindVulnerability, AdapterOptions{})
	if err := a.Apply(context.Background(), vulnTarget(t), rep, &recSink{}); err == nil {
		t.Fatal("want error")
	}
}

func TestFullPathGraphErrorGapsPackagesWithoutFindings(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	for i := range rep.Engines {
		if rep.Engines[i].Name == EngineVuln {
			rep.Engines[i] = EngineStatus{Name: EngineVuln, Status: "failed", Reason: "http 429 too many requests"}
		}
	}
	rep.vuln = vulnRun{source: vulnsource.KindHosted}
	gaps := &gapRec{}
	a := adapterFor(t, scanners.KindVulnerability, AdapterOptions{Gaps: gaps})
	sink := &recSink{}
	if err := a.Apply(context.Background(), vulnTarget(t), rep, sink); err != nil {
		t.Fatalf("scan failed: %v", err)
	}
	if len(sink.findings) != 1 {
		t.Fatalf("findings = %d", len(sink.findings))
	}
	if d := detailsOf(t, sink.findings[0].Details); d["vuln_source"] != "hosted" {
		t.Fatalf("details = %v", d)
	}
	if len(gaps.rows) != 1 || gaps.rows[0].Purl != "pkg:pypi/httpx@0.27.0" || gaps.rows[0].Cause != vulnsource.GapGraphRateLimited || gaps.rows[0].Source != "hosted" {
		t.Fatalf("gaps = %+v", gaps.rows)
	}
}

func TestFullPathSuccessReplacesGapsWithNone(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	rep.vuln = vulnRun{source: vulnsource.KindSelfHosted}
	gaps := &gapRec{}
	a := adapterFor(t, scanners.KindVulnerability, AdapterOptions{Gaps: gaps})
	sink := &recSink{}
	if err := a.Apply(context.Background(), vulnTarget(t), rep, sink); err != nil {
		t.Fatal(err)
	}
	if gaps.calls != 1 || len(gaps.rows) != 0 {
		t.Fatalf("gaps = %+v", gaps)
	}
	if d := detailsOf(t, sink.findings[0].Details); d["vuln_source"] != "self_hosted" {
		t.Fatalf("details = %v", d)
	}
}

func TestGraphGapCauseMapping(t *testing.T) {
	for reason, want := range map[string]string{
		"http 401": vulnsource.GapGraphUnauthorized, "http 429": vulnsource.GapGraphRateLimited,
		"request timed out": vulnsource.GapGraphTimeout, "unreachable: dial": vulnsource.GapGraphUnreachable,
	} {
		if got, ok := graphGapCause(EngineStatus{Name: EngineVuln, Status: "failed", Reason: reason}); !ok || got != want {
			t.Errorf("%q -> %q %v, want %q", reason, got, ok, want)
		}
	}
	if _, ok := graphGapCause(EngineStatus{Status: "ran"}); ok {
		t.Error("ran engine is not a graph failure")
	}
}
