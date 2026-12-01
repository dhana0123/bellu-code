package belluscan

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/bellu/bellucode/services/bellud/internal/scanners"
)

func loadReport(t *testing.T, name string) *Report {
	t.Helper()
	f, err := os.Open(fixturePath(name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rep, err := ParseReport(f)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

var allKinds = []scanners.Kind{scanners.KindSBOM, scanners.KindVulnerability, scanners.KindMisconfiguration, scanners.KindSecret,
	scanners.KindPosture, scanners.KindDataClassification, scanners.KindAIInventory, scanners.KindCode}

// Both fixtures must satisfy the published schema, so the parser is tested on
// the shape bellu-scan really emits. real_report.json came from the built
// binary; full_report.json covers the Kinds the tiny real project cannot.
func TestFixturesMatchPublishedSchema(t *testing.T) {
	const path = "../../../../../bellu-scan/schema/bellu-scan-output-1.json"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("schema not available (standalone checkout?): %v", err)
	}
	c := jsonschema.NewCompiler()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AddResource("schema.json", doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"real_report.json", "full_report.json"} {
		f, err := os.Open(fixturePath(name))
		if err != nil {
			t.Fatal(err)
		}
		inst, err := jsonschema.UnmarshalJSON(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := sch.Validate(inst); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSlicingPartitionsFindingsByKind(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	total, supp := 0, 0
	counts := map[scanners.Kind]int{}
	for _, k := range allKinds {
		s, err := rep.SliceKind(k)
		if err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		for _, f := range s.Findings {
			if f.Kind != string(k) {
				t.Fatalf("finding of kind %s in slice %s", f.Kind, k)
			}
		}
		counts[k] = len(s.Findings)
		total += len(s.Findings)
		supp += len(s.Suppressed)
	}
	if total != len(rep.Findings) || supp != len(rep.Suppressed) {
		t.Fatalf("slices hold %d+%d findings, report has %d+%d", total, supp, len(rep.Findings), len(rep.Suppressed))
	}
	want := map[scanners.Kind]int{scanners.KindSecret: 1, scanners.KindVulnerability: 1, scanners.KindCode: 2,
		scanners.KindMisconfiguration: 2, scanners.KindPosture: 1, scanners.KindDataClassification: 1,
		scanners.KindAIInventory: 2, scanners.KindSBOM: 1}
	if !reflect.DeepEqual(counts, want) {
		t.Fatalf("counts %v want %v", counts, want)
	}
}

// Follow-up of tasks 14.1 and 14.3: ai-engine findings of Kinds code and
// misconfiguration must survive slicing, and the engine map must list `ai`
// for those Kinds as well as for ai_inventory.
func TestAIEngineFeedsCodeAndMisconfiguration(t *testing.T) {
	for _, k := range []scanners.Kind{scanners.KindCode, scanners.KindMisconfiguration, scanners.KindAIInventory} {
		if !contains(EnginesFor(k), EngineAI) {
			t.Errorf("EnginesFor(%s) = %v lacks ai", k, EnginesFor(k))
		}
	}
	if !contains(EnginesFor(scanners.KindCode), EngineCrypto) {
		t.Errorf("kind code lacks crypto")
	}
	rep := loadReport(t, "full_report.json")
	code, _ := rep.SliceKind(scanners.KindCode)
	mis, _ := rep.SliceKind(scanners.KindMisconfiguration)
	hasAI := func(fs []Finding) bool {
		for _, f := range fs {
			if contains(f.Engines, EngineAI) {
				return true
			}
		}
		return false
	}
	if !hasAI(code.Findings) || !hasAI(mis.Findings) {
		t.Fatal("ai findings dropped by slicing")
	}
	// Selecting any of these Kinds must request the ai engine.
	if got := EnginesForKinds([]scanners.Kind{scanners.KindCode}); !contains(got, EngineAI) {
		t.Fatalf("--engines for code = %v", got)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestEnginesForKindsIsSortedUnion(t *testing.T) {
	got := EnginesForKinds([]scanners.Kind{scanners.KindVulnerability, scanners.KindSecret, scanners.KindSecret, scanners.KindPosture})
	want := []string{"iac", "secrets", "vuln"}
	if !sort.StringsAreSorted(got) || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestSliceIncompleteAndNotRun(t *testing.T) {
	rep := loadReport(t, "full_report.json")
	for i := range rep.Engines {
		if rep.Engines[i].Name == "crypto" {
			rep.Engines[i] = EngineStatus{Name: "crypto", Status: "failed", Reason: "panic"}
		}
		if rep.Engines[i].Name == "vuln" {
			rep.Engines[i] = EngineStatus{Name: "vuln", Status: "skipped", Reason: "required engine sbom failed"}
		}
	}
	code, _ := rep.SliceKind(scanners.KindCode)
	if why, bad := code.Incomplete(); !bad || !strings.Contains(why, "crypto failed: panic") {
		t.Fatalf("code: %q %v", why, bad)
	}
	vuln, _ := rep.SliceKind(scanners.KindVulnerability)
	if why, bad := vuln.Incomplete(); !bad || !strings.Contains(why, "skipped") {
		t.Fatalf("vuln: %q %v", why, bad)
	}
	sec, _ := rep.SliceKind(scanners.KindSecret)
	if _, bad := sec.Incomplete(); bad {
		t.Fatal("secrets reported incomplete")
	}
	rep.Engines = rep.Engines[:1] // only "ai" left
	if _, err := rep.SliceKind(scanners.KindSecret); err == nil {
		t.Fatal("kind with no engine in the report sliced")
	} else if _, ok := err.(ErrKindNotRun); !ok {
		t.Fatalf("err %T", err)
	}
	if _, err := rep.SliceKind("nope"); err == nil {
		t.Fatal("unknown kind sliced")
	}
}

func TestParseReportRejectsBadInput(t *testing.T) {
	for name, in := range map[string]string{
		"empty":       ``,
		"no version":  `{"tool":{"name":"bellu-scan"},"engines":[]}`,
		"no tool":     `{"schema_version":"1.0","engines":[]}`,
		"bad version": `{"schema_version":"x.y"}`,
		"truncated":   `{"schema_version":"1.0","tool":`,
	} {
		if _, err := ParseReport(strings.NewReader(in)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(map[string]any{"schema_version": "3.1"})
	if _, err := ParseReport(&buf); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("major 3: %v", err)
	}
}

func TestRealReportParses(t *testing.T) {
	rep := loadReport(t, "real_report.json")
	if len(rep.Findings) != 5 || len(rep.Engines) != 6 {
		t.Fatalf("%d findings %d engines", len(rep.Findings), len(rep.Engines))
	}
	// Findings of Kind code from the crypto engine, and ai_inventory from ai.
	code, err := rep.SliceKind(scanners.KindCode)
	if err != nil || len(code.Findings) != 1 || code.Findings[0].Engines[0] != "crypto" {
		t.Fatalf("code slice: %v %+v", err, code.Findings)
	}
}
