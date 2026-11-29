package codescan

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
)

func fptr(v float64) *float64 { return &v }

func baseResult() UsableResult {
	return UsableResult{
		RuleID: "js/sql-injection", Message: "SQL built from input", Level: "warning",
		URI: "src/db.js", StartLine: 3, EndLine: 3, Snippet: "db.query('x' + id)",
	}
}

func TestMapToFindingBasics(t *testing.T) {
	opts := MapOptions{AssetID: "repo1", Version: "1.2.3"}
	r := baseResult()
	r.SecuritySeverity = fptr(8.1)
	r.Tags = []string{"external/cwe/cwe-89", "security", "low"}
	r.RuleName = "SQL injection"
	f, err := MapToFinding(opts, r)
	if err != nil {
		t.Fatal(err)
	}
	if f.Severity != findings.SevHigh || f.Status != findings.StatusOpen || f.Source != "foxguard" ||
		f.SourceRevision != "1.2.3" || f.Type != findings.TypeCodeVulnerability || f.AssetID != "repo1" {
		t.Fatalf("unexpected finding %+v", f)
	}
	var d map[string]any
	if err := json.Unmarshal(f.Details, &d); err != nil {
		t.Fatal(err)
	}
	if len(d) != 5 || d["verification_state"] != "unverified" || d["rule_name"] != "SQL injection" {
		t.Fatalf("details %v", d)
	}
	if c := d["cwe"].([]any); len(c) != 1 || c[0] != "CWE-89" {
		t.Fatalf("cwe %v", c)
	}
}

func TestSeverityPrecedence(t *testing.T) {
	r := baseResult()
	r.Tags = []string{"critical"}
	if got := rawSeverity(r); got != "critical" {
		t.Fatalf("word: %s", got)
	}
	r.SecuritySeverity = fptr(5)
	if got := rawSeverity(r); got != "medium" {
		t.Fatalf("band: %s", got)
	}
	r.SecuritySeverity, r.Tags, r.Level = nil, nil, "error"
	if got := rawSeverity(r); got != "error" {
		t.Fatalf("level: %s", got)
	}
	r.Level = "weird"
	f, _ := MapToFinding(MapOptions{AssetID: "a"}, r)
	if f.Severity != findings.SevInfo || !f.UnmappedSeverity {
		t.Fatalf("unmapped: %+v", f)
	}
}

func TestIDStableAcrossLineAndRoot(t *testing.T) {
	a, b := baseResult(), baseResult()
	b.StartLine, b.EndLine = 40, 40
	b.Snippet = "  db.query('x' +   id)  "
	fa, _ := MapToFinding(MapOptions{AssetID: "r", RepoRoot: "/tmp/one"}, a)
	fb, _ := MapToFinding(MapOptions{AssetID: "r", RepoRoot: "/tmp/two"}, b)
	if fa.ID != fb.ID {
		t.Fatal("id changed with line, whitespace or root")
	}
	b.RuleID = "JS/SQL-Injection"
	fc, _ := MapToFinding(MapOptions{AssetID: "r"}, b)
	if fc.ID == fa.ID {
		t.Fatal("rule id is part of the ID input as given")
	}
}

func TestRedactionAndExcerptBound(t *testing.T) {
	secret := "AKIAIOSFODNN7EXAMPLE"
	r := baseResult()
	r.Snippet = "aws_secret_access_key = \"" + secret + "\"\n" + strings.Repeat("é", 400)
	r.Message = "found key " + secret
	f, err := MapToFinding(MapOptions{AssetID: "r"}, r)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(f)
	if strings.Contains(string(all), secret) {
		t.Fatalf("secret stored: %s", all)
	}
	ex := f.Evidence[0].Excerpt
	if len(ex) > 500 || !utf8.ValidString(ex) {
		t.Fatalf("excerpt len %d valid %v", len(ex), utf8.ValidString(ex))
	}
}

func TestMergeSuppressAndSkip(t *testing.T) {
	a, b := baseResult(), baseResult()
	b.StartLine, b.EndLine = 9, 9
	a.Suppressed, b.Suppressed = true, true
	c := baseResult()
	c.RuleID = ""
	d := baseResult()
	d.URI = "../etc/passwd"
	out := MapResults(MapOptions{AssetID: "r"}, []UsableResult{a, b, c, d})
	if len(out.Findings) != 1 || out.Skipped != 2 {
		t.Fatalf("got %d findings, %d skipped", len(out.Findings), out.Skipped)
	}
	f := out.Findings[0]
	if len(f.Evidence) != 2 || f.Status != findings.StatusIgnored || f.IgnoreReason != "inline" {
		t.Fatalf("%+v", f)
	}
	b.Suppressed = false
	out = MapResults(MapOptions{AssetID: "r"}, []UsableResult{a, b})
	if out.Findings[0].Status != findings.StatusOpen || out.Findings[0].IgnoreReason != "" {
		t.Fatal("a non-suppressed result must keep the finding open")
	}
	if _, err := MapToFinding(MapOptions{}, c); !errors.Is(err, ErrSkipped) {
		t.Fatal("want ErrSkipped")
	}
}

func TestEvidenceCap(t *testing.T) {
	var rs []UsableResult
	for i := 1; i <= findings.MaxEvidence+10; i++ {
		r := baseResult()
		r.StartLine, r.EndLine = i, i
		rs = append(rs, r)
	}
	out := MapResults(MapOptions{AssetID: "r"}, rs)
	if len(out.Findings) != 1 || len(out.Findings[0].Evidence) != findings.MaxEvidence {
		t.Fatalf("evidence %d", len(out.Findings[0].Evidence))
	}
}

func TestFlaggedTextReadIsConfined(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "x.go"), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("l1\nl2\nl3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "x.go"), filepath.Join(root, "link.go")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if got := flaggedText(root, "a.go", 2, 3, ""); got != "l2\nl3\n" {
		t.Fatalf("got %q", got)
	}
	if got := flaggedText(root, "link.go", 1, 1, ""); got != "" {
		t.Fatalf("symlink escaped: %q", got)
	}
}
