package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

const model = "claude-sonnet-4-6"

func sse(events ...string) []byte {
	var b strings.Builder
	for _, e := range events {
		b.WriteString("data: " + e + "\n\n")
	}
	return []byte(b.String())
}

var okStream = sse(
	`{"type":"content_block_start","content_block":{"type":"text"}}`,
	`{"type":"content_block_delta","delta":{"type":"text_delta","text":"reading"}}`,
	`{"type":"content_block_start","content_block":{"type":"tool_use","id":"toolu_01abcDEF","name":"read"}}`,
	`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
)

const readTool = `{"name":"read","description":"d","input_schema":{"type":"object","properties":{"path":{"type":"string"}}}}`

func req(extra, messages string, status int, resp []byte) Exchange {
	body := `{"model":"` + model + `","max_tokens":32000,"tools":[` + readTool + `]` + extra + `,"messages":` + messages + `}`
	return Exchange{Method: "POST", Path: "/messages?beta=true", Body: json.RawMessage(body), Status: status, Response: resp}
}

const turn1 = `[{"role":"user","content":"hi"}]`
const turn2 = `[{"role":"user","content":"hi"},{"role":"assistant","content":[{"type":"thinking","thinking":"t","signature":"s"},{"type":"tool_use","id":"toolu_01abcDEF","name":"read","input":{}}]}]`
const turn2NoThinking = `[{"role":"user","content":"hi"},{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01abcDEF","name":"read","input":{}}]}]`

const think = `,"thinking":{"type":"adaptive"},"output_config":{"effort":"high"}`

func fixtures() map[string][2][]Exchange {
	both := []Exchange{req(think, turn1, 200, okStream), req(think, turn2, 200, okStream)}
	return map[string][2][]Exchange{
		"equal": {both, both},
		"reasoning-field-differs": {both, {
			req(`,"thinking":{"type":"enabled","budget_tokens":8000}`, turn1, 200, okStream),
			req(`,"thinking":{"type":"enabled","budget_tokens":8000}`, turn2NoThinking, 200, okStream),
		}},
		"one-sided-rejection": {both, {
			req(think, turn1, 400, []byte(`{"error":"thinking not supported"}`)),
			req("", turn1, 200, okStream),
		}},
		"no-request": {both, nil},
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, got) {
		t.Errorf("%s differs from golden:\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func TestCompareAndReportGolden(t *testing.T) {
	fx := fixtures()
	for _, name := range []string{"equal", "reasoning-field-differs", "one-sided-rejection", "no-request"} {
		t.Run(name, func(t *testing.T) {
			pair := fx[name]
			d1 := Compare(model, pair[0], pair[1])
			d2 := Compare(model, pair[0], pair[1])
			if !jsonEq(d1, d2) {
				t.Fatal("same inputs gave different diffs")
			}
			var buf bytes.Buffer
			WriteReport(&buf, []CaseResult{{Case: Case{Provider: "anthropic", Model: model}, Diffs: d1}}, nil)
			golden(t, name, buf.Bytes())
			wantMismatch := name != "equal"
			if HasMismatch(d1) != wantMismatch {
				t.Fatalf("HasMismatch = %v, diffs %+v", HasMismatch(d1), d1)
			}
		})
	}
}

func TestCompareDetectsReasoningFieldAndReplay(t *testing.T) {
	pair := fixtures()["reasoning-field-differs"]
	fields := map[string]string{}
	for _, d := range Compare(model, pair[0], pair[1]) {
		fields[d.Field] = d.Severity
	}
	for _, f := range []string{"thinking", "output_config", "replayed reasoning"} {
		if fields[f] != SevMismatch {
			t.Errorf("%s: severity %q, want mismatch (%v)", f, fields[f], fields)
		}
	}
}

func TestCompareOneSidedRejection(t *testing.T) {
	pair := fixtures()["one-sided-rejection"]
	for _, d := range Compare(model, pair[0], pair[1]) {
		if d.Field == "acceptance" && d.Severity == SevMismatch && d.Oracle == "accepted (200)" && d.Bellu == "rejected (400)" {
			return
		}
	}
	t.Fatal("no acceptance mismatch")
}

func TestReportNoKeys(t *testing.T) {
	var res []CaseResult
	for _, c := range DefaultCases {
		res = append(res, CaseResult{Case: c, Skipped: c.SkipReason(func(string) string { return "" })})
	}
	var buf bytes.Buffer
	WriteReport(&buf, res, nil)
	golden(t, "no-keys", buf.Bytes())
	if !strings.HasPrefix(buf.String(), "skipped: no keys") || ExitCode(res, false) != ExitOK {
		t.Fatalf("output %q exit %d", buf.String(), ExitCode(res, false))
	}
}

func TestExitCodesAndSecretScrub(t *testing.T) {
	mism := []CaseResult{{Case: Case{Provider: "openai", Model: "m"}, Diffs: []Diff{{Field: "thinking", Oracle: "sk-secret-12345", Bellu: "absent", Severity: SevMismatch}}}}
	if ExitCode(mism, false) != ExitMismatch || ExitCode(mism, true) != ExitFailure {
		t.Fatal("exit codes")
	}
	var buf bytes.Buffer
	WriteReport(&buf, mism, []string{"sk-secret-12345"})
	if strings.Contains(buf.String(), "sk-secret-12345") || !strings.Contains(buf.String(), redacted) {
		t.Fatalf("secret leaked: %s", buf.String())
	}
}

func TestRunWithoutKeysExitsZero(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(nil, &out, &errb, func(string) string { return "" }); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "skipped: no keys") {
		t.Fatal(out.String())
	}
}

func jsonEq(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
