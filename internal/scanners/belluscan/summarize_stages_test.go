package belluscan

import (
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/scanners"
)

func TestSummarizeStagesMergesStageReports(t *testing.T) {
	stages := []stage{
		{Engines: []string{EngineSecrets, EngineAI, EngineSBOM, EngineVuln}, Kinds: []scanners.Kind{scanners.KindSecret, scanners.KindVulnerability}},
		{Engines: []string{EngineAI, EngineCode, EngineCrypto}, Kinds: []scanners.Kind{scanners.KindCode}},
	}
	rep1 := &Report{
		Tool: Tool{Version: "1.0.0", RulePackVersion: "rp-1"},
		Findings: []Finding{
			{Kind: "secret", Severity: "high"},
			{Kind: "vulnerability", Severity: "critical"},
			{Kind: "code", Severity: "low"}, // not covered by stage 1
		},
		Engines: []EngineStatus{
			{Name: EngineSecrets, Status: "ran"},
			{Name: EngineAI, Status: "ran"},
			{Name: EngineSBOM, Status: "ran"},
			{Name: EngineVuln, Status: "ran", DataSource: "bellu-intel", UnresolvedPurls: 3},
			{Name: EngineCode, Status: "skipped", Reason: "not requested"},
		},
		Warnings: []Warning{{Code: "W1"}},
	}
	rep2 := &Report{
		Tool: Tool{Version: "1.0.1", RulePackVersion: "rp-2"},
		Findings: []Finding{
			{Kind: "code", Severity: "medium"},
			{Kind: "code", Severity: "high"},
			{Kind: "secret", Severity: "high"}, // stage 1 covers secrets
		},
		Engines: []EngineStatus{
			{Name: EngineAI, Status: "failed", Reason: "boom"},
			{Name: EngineCode, Status: "ran"},
			{Name: EngineCrypto, Status: "ran"},
			{Name: EngineVuln, Status: "skipped", Reason: "not requested"},
		},
		Warnings: []Warning{{Code: "W1"}, {Code: "W2"}},
	}

	s := summarizeStages(stages, []*Report{rep1, rep2}, SubmitOptions{})

	if s.ToolVersion != "1.0.1" || s.RulePackVersion != "rp-2" {
		t.Errorf("tool = %q/%q, want the last report's", s.ToolVersion, s.RulePackVersion)
	}
	wantSev := map[string]int{"high": 2, "critical": 1, "medium": 1}
	if !reflect.DeepEqual(s.Severity, wantSev) {
		t.Errorf("severity = %v, want %v", s.Severity, wantSev)
	}
	status := map[string]string{}
	for _, e := range s.Engines {
		status[e.Name] = e.Status
	}
	want := map[string]string{
		EngineSecrets: "ran", EngineAI: "failed", EngineSBOM: "ran",
		EngineVuln: "ran", EngineCode: "ran", EngineCrypto: "ran",
	}
	if !reflect.DeepEqual(status, want) || len(s.Engines) != len(want) {
		t.Errorf("engines = %+v, want statuses %v", s.Engines, want)
	}
	if s.DataSource != "bellu-intel" || s.UnresolvedPurls != 3 {
		t.Errorf("vuln source = %q/%d, want bellu-intel/3 from stage 1", s.DataSource, s.UnresolvedPurls)
	}
	wantW := []string{"bellu-scan warning W1 (1)", "bellu-scan warning W2 (1)"}
	if !reflect.DeepEqual(s.Warnings, wantW) {
		t.Errorf("warnings = %q, want %q", s.Warnings, wantW)
	}
	if s.Mode != ModeFull || s.Partial || s.Baseline {
		t.Errorf("mode/partial/baseline = %q/%v/%v, want full/false/false", s.Mode, s.Partial, s.Baseline)
	}
}

func TestSummarizeStagesFailedEntryKeepsItsVulnSource(t *testing.T) {
	stages := []stage{
		{Engines: []string{EngineVuln}, Kinds: []scanners.Kind{scanners.KindVulnerability}},
		{Engines: []string{EngineVuln, EngineCode}, Kinds: []scanners.Kind{scanners.KindCode}},
	}
	rep1 := &Report{Engines: []EngineStatus{{Name: EngineVuln, Status: "failed", DataSource: "a"}}}
	rep2 := &Report{Engines: []EngineStatus{{Name: EngineVuln, Status: "ran", DataSource: "b", UnresolvedPurls: 9}}}
	s := summarizeStages(stages, []*Report{rep1, rep2}, SubmitOptions{})
	if len(s.Engines) != 1 || s.Engines[0].Status != "failed" || s.DataSource != "a" || s.UnresolvedPurls != 0 {
		t.Errorf("got engines %+v source %q/%d, want the failed entry and its source", s.Engines, s.DataSource, s.UnresolvedPurls)
	}
}

func TestSummarizeStagesScanOptions(t *testing.T) {
	stages := []stage{{Engines: []string{EngineSecrets}, Kinds: []scanners.Kind{scanners.KindSecret}}}
	reps := []*Report{{Skipped: []SkippedFile{{}}}, {Skipped: []SkippedFile{{}}}}
	s := summarizeStages(stages, reps, SubmitOptions{Mode: ModeDiff, Baseline: "main", Engines: []string{EngineSecrets}})
	if s.Mode != ModeDiff || !s.Partial || !s.Baseline {
		t.Errorf("mode/partial/baseline = %q/%v/%v, want diff/true/true", s.Mode, s.Partial, s.Baseline)
	}
	if want := []string{"bellu-scan skipped 1 file(s)"}; !reflect.DeepEqual(s.Warnings, want) {
		t.Errorf("warnings = %q, want %q", s.Warnings, want)
	}
}
