package belluscan

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
	"github.com/bellu/bellucode/services/bellud/internal/graph/batch"
	"github.com/bellu/bellucode/services/bellud/internal/scanners"
	"github.com/bellu/bellucode/services/bellud/internal/scanners/sbomstore"
	"github.com/bellu/bellucode/services/bellud/internal/store/sqlite"
	sqlitemigrations "github.com/bellu/bellucode/services/bellud/migrations/sqlite"
)

type recSink struct {
	mu       sync.Mutex
	findings []findings.Finding
	errs     []string
	batches  []batch.Batch
	seen     []string
}

func (s *recSink) Findings(fs []findings.Finding) error {
	s.mu.Lock()
	s.findings = append(s.findings, fs...)
	s.mu.Unlock()
	return nil
}
func (s *recSink) ScannerError(in, cause string) error {
	s.mu.Lock()
	s.errs = append(s.errs, cause)
	s.mu.Unlock()
	return nil
}
func (s *recSink) Seen(id string) { s.mu.Lock(); s.seen = append(s.seen, id); s.mu.Unlock() }
func (s *recSink) Batch(b batch.Batch) error {
	s.mu.Lock()
	s.batches = append(s.batches, b)
	s.mu.Unlock()
	return nil
}

var tgt = scanners.Target{Type: scanners.TargetRepository, ID: "repo-1", Path: "/work/project"}

func adapterFor(t *testing.T, k scanners.Kind, o AdapterOptions) *Adapter {
	t.Helper()
	bin, _ := fake(t, catFull())
	a, err := NewAdapter(newCo(t, bin, nil), k, o)
	if err != nil {
		t.Fatal(err)
	}
	a.o.Now = func() time.Time { return time.Unix(1700000000, 0) }
	return a
}

func TestMapFindingsPerKind(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	o := MapOptions{AssetID: "repo-1", ToolVersion: "0.1.0", RulePackVersion: "2025.1.0", Now: time.Unix(1, 0)}
	type want struct {
		n    int
		typ  findings.Type
		cat  string
		sev  findings.Severity
		rule string
	}
	for k, w := range map[scanners.Kind]want{
		scanners.KindSecret:             {1, findings.TypeSecret, "secrets", findings.SevCritical, "secrets.aws.access-key"},
		scanners.KindVulnerability:      {1, findings.TypeVulnerability, "vulnerabilities", findings.SevHigh, "CVE-2024-0001"},
		scanners.KindCode:               {3, findings.TypeCodeVulnerability, "code_and_dependencies", findings.SevMedium, "crypto.python.weak-hash"},
		scanners.KindMisconfiguration:   {2, findings.TypeMisconfiguration, "code_and_dependencies", findings.SevHigh, "iac.docker.base-image-latest-tag"},
		scanners.KindPosture:            {1, findings.TypeMisconfiguration, "code_and_dependencies", findings.SevLow, "iac.posture.root-user"},
		scanners.KindDataClassification: {1, findings.TypeDataExposure, "data_security", findings.SevLow, "secrets.data.email"},
	} {
		s, _ := rep.SliceKind(k)
		got := MapFindings(s, o)
		if len(got) != w.n {
			t.Fatalf("%s: %d findings, want %d", k, len(got), w.n)
		}
		var f *findings.Finding
		for i := range got {
			if got[i].RuleID == w.rule {
				f = &got[i]
			}
		}
		if f == nil {
			t.Fatalf("%s: rule %s missing", k, w.rule)
		}
		if f.Type != w.typ || string(f.Category) != w.cat || f.Severity != w.sev {
			t.Errorf("%s: %s/%s/%s", k, f.Type, f.Category, f.Severity)
		}
		if f.Source != string(k) || f.SourceRevision != "0.1.0" || f.RulePackVersion != "2025.1.0" || f.AssetID != "repo-1" {
			t.Errorf("%s: source fields %+v", k, f)
		}
	}
	if got := MapFindings(Slice{Kind: scanners.KindSBOM}, o); got != nil {
		t.Fatal("sbom produced findings")
	}
}

func TestAIFindingsGetAICategory(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	s, _ := rep.SliceKind(scanners.KindCode)
	for _, f := range MapFindings(s, MapOptions{AssetID: "a"}) {
		if f.RuleID == "ai.code.hf-remote-code" && f.Category != "ai_security" {
			t.Errorf("category %s", f.Category)
		}
	}
}

func TestMappedIDsAreStableAcrossLineShifts(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	s, _ := rep.SliceKind(scanners.KindCode)
	a := MapFindings(s, MapOptions{AssetID: "a"})
	// Same stable_id, different line: same ID. Different asset: different ID.
	s2 := s
	s2.Findings = append([]Finding(nil), s.Findings...)
	for i := range s2.Findings {
		s2.Findings[i].StartLine += 10
	}
	b := MapFindings(s2, MapOptions{AssetID: "a"})
	c := MapFindings(s, MapOptions{AssetID: "other"})
	for i := range a {
		if a[i].ID != b[i].ID {
			t.Errorf("ID changed with line shift")
		}
		if a[i].ID == c[i].ID {
			t.Errorf("ID shared across assets")
		}
		if len(a[i].ID) != 32 {
			t.Errorf("ID %q", a[i].ID)
		}
	}
}

func TestSuppressedBecomeIgnored(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	s, _ := rep.SliceKind(scanners.KindCode)
	var ign *findings.Finding
	fs := MapFindings(s, MapOptions{AssetID: "a"})
	for i := range fs {
		if fs[i].Status == findings.StatusIgnored {
			ign = &fs[i]
		}
	}
	if ign == nil || ign.IgnoreReason != "inline" {
		t.Fatalf("suppressed finding not ignored: %+v", ign)
	}
}

func TestSecretDetailsAreRedactedAndMinimal(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	rep.Findings[0].Evidence = "token=AKIAIOSFODNN7EXAMPLE rest"
	s, _ := rep.SliceKind(scanners.KindSecret)
	f := MapFindings(s, MapOptions{AssetID: "a"})[0]
	blob, _ := json.Marshal(f)
	if strings.Contains(string(blob), "AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("secret value stored: %s", blob)
	}
	var d map[string]any
	_ = json.Unmarshal(f.Details, &d)
	if d["redacted"] != "AKIA****" || d["verification_state"] != nil {
		t.Fatalf("details %v", d)
	}
}

func TestCodeDetailsShape(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	s, _ := rep.SliceKind(scanners.KindCode)
	for _, f := range MapFindings(s, MapOptions{AssetID: "a"}) {
		var d struct {
			CWE   []string `json:"cwe"`
			State string   `json:"verification_state"`
		}
		if err := json.Unmarshal(f.Details, &d); err != nil || len(d.CWE) != 1 || d.State != "unverified" {
			t.Fatalf("%s: %s %v", f.RuleID, f.Details, err)
		}
	}
}

func TestVulnerabilityEvidenceNamesPackage(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	s, _ := rep.SliceKind(scanners.KindVulnerability)
	f := MapFindings(s, MapOptions{AssetID: "a"})[0]
	if f.Evidence[0].Kind != "package" || f.Evidence[0].Ref != "pkg:pypi/openai@1.0.0" {
		t.Fatalf("%+v", f.Evidence)
	}
}

func TestApplyFindingKindsAndResolveSafety(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	for _, k := range []scanners.Kind{scanners.KindSecret, scanners.KindCode, scanners.KindMisconfiguration, scanners.KindVulnerability} {
		a := adapterFor(t, k, AdapterOptions{})
		sink := &recSink{}
		if err := a.Apply(context.Background(), tgt, rep, sink); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		if len(sink.findings) == 0 || len(sink.seen) != len(sink.findings) {
			t.Fatalf("%s: %d findings, %d seen", k, len(sink.findings), len(sink.seen))
		}
		for _, f := range sink.findings {
			if f.Source != string(k) {
				t.Errorf("%s: finding source %s", k, f.Source)
			}
		}
		if k == scanners.KindCode {
			if len(sink.batches) != 1 || len(sink.batches[0].Entities) != len(sink.findings) {
				t.Fatalf("code link batch: %+v", sink.batches)
			}
		}
		if k == scanners.KindVulnerability && !hasErr(sink, "2 package(s) could not be resolved") {
			t.Errorf("unresolved purls not reported: %v", sink.errs)
		}
	}
}

func hasErr(s *recSink, sub string) bool {
	for _, e := range s.errs {
		if strings.Contains(e, sub) {
			return true
		}
	}
	return false
}

func TestApplyFailsOnIncompleteEngineWithoutWriting(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	for i := range rep.Engines {
		if rep.Engines[i].Name == "ai" {
			rep.Engines[i] = EngineStatus{Name: "ai", Status: "failed", Reason: "rule error"}
		}
	}
	a := adapterFor(t, scanners.KindCode, AdapterOptions{})
	sink := &recSink{}
	err := a.Apply(context.Background(), tgt, rep, sink)
	if err == nil || !strings.Contains(err.Error(), "ai failed: rule error") {
		t.Fatalf("err %v", err)
	}
	if len(sink.findings) != 0 || len(sink.batches) != 0 || len(sink.seen) != 0 {
		t.Fatal("partial output written")
	}
	if !hasErr(sink, "ai failed") {
		t.Fatalf("no scanner error row: %v", sink.errs)
	}
	// Secrets are unaffected by the failed ai engine.
	if err := adapterFor(t, scanners.KindSecret, AdapterOptions{}).Apply(context.Background(), tgt, rep, &recSink{}); err != nil {
		t.Fatal(err)
	}
}

func TestReportWarningsAreWrittenOnce(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	rep.Warn("egress_not_enforced: test")
	total := 0
	for _, k := range []scanners.Kind{scanners.KindSecret, scanners.KindCode, scanners.KindSBOM} {
		sink := &recSink{}
		if err := adapterFor(t, k, AdapterOptions{}).Apply(context.Background(), tgt, rep, sink); err != nil {
			t.Fatal(err)
		}
		for _, e := range sink.errs {
			if strings.HasPrefix(e, "warning: ") {
				total++
			}
		}
	}
	// egress warning + file_limit_reached(2) + skipped files, written once.
	if total != 3 {
		t.Fatalf("warning rows = %d, want 3", total)
	}
}

func TestSBOMAdapterWritesGraphAndStore(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, t.TempDir(), "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store := sbomstore.New(db)
	root := t.TempDir()
	tg := scanners.Target{Type: scanners.TargetRepository, ID: "repo-1", Path: root}
	rep := loadReport(t, "full_report.json")
	a := adapterFor(t, scanners.KindSBOM, AdapterOptions{SBOMStore: store})
	sink := &recSink{}
	if err := a.Apply(ctx, tg, rep, sink); err != nil {
		t.Fatal(err)
	}
	if len(sink.findings) != 0 {
		t.Fatal("sbom kind wrote findings")
	}
	b := sink.batches[0]
	if b.Collector != "syft:repo-1" || len(b.Entities) != 3 || len(b.Relations) != 2 {
		t.Fatalf("batch %s %d entities %d relations", b.Collector, len(b.Entities), len(b.Relations))
	}
	sb, meta, ok, err := store.Latest(ctx, "repo-1")
	if err != nil || !ok || meta.PackageCount != 2 || sb.Packages[0].Ecosystem != "pypi" {
		t.Fatalf("store: %+v %+v %v %v", sb, meta, ok, err)
	}
}

func TestInventoryBatchDedupesAndLinksRepository(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	s, _ := rep.SliceKind(scanners.KindAIInventory)
	b, err := InventoryBatch(tgt, s)
	if err != nil {
		t.Fatal(err)
	}
	// repository + one ai_service (two findings, same file and SDK) + one relation.
	if len(b.Entities) != 2 || len(b.Relations) != 1 || b.Entities[1].Type != "ai_service" || b.Relations[0].Type != "ai_runs_in" {
		t.Fatalf("%+v", b)
	}
	sink := &recSink{}
	if err := adapterFor(t, scanners.KindAIInventory, AdapterOptions{}).Apply(context.Background(), tgt, rep, sink); err != nil || len(sink.findings) != 0 || len(sink.batches) != 1 {
		t.Fatalf("%v %+v", err, sink)
	}
}

func TestApplyKindNotRun(t *testing.T) {
	rep := loadReport(t, "real_report.json")
	rep.Engines = rep.Engines[:1] // ai only
	sink := &recSink{}
	err := adapterFor(t, scanners.KindSecret, AdapterOptions{}).Apply(context.Background(), tgt, rep, sink)
	if err == nil || !strings.Contains(err.Error(), "no engine for kind") {
		t.Fatalf("err %v", err)
	}
}

// End to end through the real findings store: fake binary -> Coordinator ->
// adapters -> findings.JobSink, and a failed run leaves earlier findings.
func TestRunThroughFindingsStore(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, t.TempDir(), "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	fs := findings.New(db)
	bin, _ := fake(t, catFull())
	co := newCo(t, bin, nil)
	root := t.TempDir()
	tg := scanners.Target{Type: scanners.TargetRepository, ID: "repo-1", Path: root}
	adapters, err := NewAdapters(co, AdapterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(adapters) != 6 {
		t.Fatalf("%d adapters", len(adapters))
	}
	for _, a := range adapters {
		js := scanners.FindingsSink{JobSink: fs.JobSink(ctx, findings.ScanRef{JobID: "j-" + string(a.Kind())})}
		if err := a.Run(ctx, tg, js); err != nil {
			t.Fatalf("%s: %v", a.Kind(), err)
		}
		if n, err := js.ResolveMissing(ctx, tg, a.Kind()); err != nil || n != 0 {
			t.Fatalf("%s: resolve %d %v", a.Kind(), n, err)
		}
	}
	res, err := fs.List(ctx, findings.ListQuery{AssetID: "repo-1", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 7 { // secret 1, vulnerability 1, code 3 (one ignored), misconfiguration 2
		t.Fatalf("stored %d findings, want 7", len(res.Items))
	}
	// A later run without the secret resolves it; the other Kinds are untouched.
	rep := loadReport(t, "full_report.json")
	rep.Findings = rep.Findings[1:]
	raw, _ := json.Marshal(rep)
	next := filepath.Join(t.TempDir(), "next.json")
	if err := os.WriteFile(next, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	bin2, _ := fake(t, "cat '"+next+"'\n")
	co2 := newCo(t, bin2, nil)
	sa, _ := NewAdapter(co2, scanners.KindSecret, AdapterOptions{})
	js := scanners.FindingsSink{JobSink: fs.JobSink(ctx, findings.ScanRef{JobID: "j2"})}
	if err := sa.Run(ctx, tg, js); err != nil {
		t.Fatal(err)
	}
	if n, err := js.ResolveMissing(ctx, tg, scanners.KindSecret); err != nil || n != 1 {
		t.Fatalf("resolved %d, %v", n, err)
	}

	// A failed run (exit 3) returns an error before any ResolveMissing, so the
	// findings of the last good scan stay open.
	bin3, _ := fake(t, "echo broken >&2\nexit 3\n")
	ca, _ := NewAdapter(newCo(t, bin3, nil), scanners.KindCode, AdapterOptions{})
	if err := ca.Run(ctx, tg, scanners.FindingsSink{JobSink: fs.JobSink(ctx, findings.ScanRef{JobID: "j3"})}); err == nil {
		t.Fatal("exit 3 did not fail the adapter")
	}
	open, _ := fs.List(ctx, findings.ListQuery{AssetID: "repo-1", Statuses: []findings.Status{findings.StatusOpen}, Limit: 100})
	// 7 stored, the resolved secret excluded. The ignored one still shows as open
	// here: its status comes from the event projector, which this test does not run.
	if len(open.Items) != 6 {
		t.Fatalf("open = %d, want 6", len(open.Items))
	}
}
