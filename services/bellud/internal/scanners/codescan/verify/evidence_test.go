package verify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
)

func repo(t *testing.T) string {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "a.js"), []byte("one\n  const x =\n\tq(1);\nlast\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCheckEvidence(t *testing.T) {
	d := repo(t)
	cases := []struct {
		ev  AssessmentEvidence
		ok  bool
		why string
	}{
		{AssessmentEvidence{"a.js", 2, 3, "const x = q(1);"}, true, ""},
		{AssessmentEvidence{"a.js", 4, 4, "last"}, true, ""},
		{AssessmentEvidence{"nope.js", 1, 1, "one"}, false, ReasonFileMissing},
		{AssessmentEvidence{"../a.js", 1, 1, "one"}, false, ReasonFileMissing},
		{AssessmentEvidence{"a.js", 0, 1, "one"}, false, ReasonLineRangeOOB},
		{AssessmentEvidence{"a.js", 1, 5, "one"}, false, ReasonLineRangeOOB},
		{AssessmentEvidence{"a.js", 1, 1, "last"}, false, ReasonExcerptNotFound},
	}
	for _, c := range cases {
		ok, why := CheckEvidence(d, c.ev)
		if ok != c.ok || why != c.why {
			t.Errorf("%+v: got %v %q", c.ev, ok, why)
		}
	}
}

func TestEvaluateAndApply(t *testing.T) {
	d := repo(t)
	good := AssessmentEvidence{"a.js", 1, 1, "one"}
	bad := AssessmentEvidence{"a.js", 1, 1, "zzz"}
	if o, _ := Evaluate(d, Assessment{Verdict: "supports", Evidence: []AssessmentEvidence{good}}); o.State != StateConfirmed || o.EvidenceMethod != "deterministic" {
		t.Fatalf("%+v", o)
	}
	if o, _ := Evaluate(d, Assessment{Verdict: "rejects", Evidence: []AssessmentEvidence{good}}); o.State != StateAIRejects || o.EvidenceMethod != "" {
		t.Fatalf("%+v", o)
	}
	if o, _ := Evaluate(d, Assessment{Verdict: "supports", Evidence: []AssessmentEvidence{good, bad}}); o.State != StateAISupports || len(o.Failed) != 1 {
		t.Fatalf("%+v", o)
	}
	if o, _ := Evaluate(d, Assessment{Verdict: "supports"}); o.State != StateAISupports {
		t.Fatalf("no evidence must not confirm: %+v", o)
	}
	if _, ok := Evaluate(d, Assessment{Verdict: "maybe"}); ok {
		t.Fatal("invalid verdict accepted")
	}

	f := findings.Finding{Status: "open", Severity: "high", Details: json.RawMessage(`{"cwe":["CWE-89"]}`)}
	got, ok, err := ApplyAssessment(f, d, Assessment{Verdict: "rejects", Reason: strings.Repeat("é", 3000), Evidence: []AssessmentEvidence{bad}})
	if err != nil || !ok {
		t.Fatal(err, ok)
	}
	if got.Status != f.Status || got.Severity != f.Severity {
		t.Fatal("status/severity changed")
	}
	var m struct {
		State      string     `json:"verification_state"`
		CWE        []string   `json:"cwe"`
		Assessment Assessment `json:"assessment"`
	}
	if err := json.Unmarshal(got.Details, &m); err != nil {
		t.Fatal(err)
	}
	if m.State != StateAIRejects || len(m.CWE) != 1 || len([]rune(m.Assessment.Reason)) != MaxReasonChars || len(m.Assessment.FailedEvidence) != 1 {
		t.Fatalf("%+v", m)
	}
	un, ok, _ := ApplyAssessment(f, d, Assessment{Verdict: ""})
	if ok || string(un.Details) != string(f.Details) {
		t.Fatal("invalid verdict changed finding")
	}
}
