package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

const goJSON = `{"Action":"run","Package":"m/a","Test":"TestOK"}
{"Action":"pass","Package":"m/a","Test":"TestOK","Elapsed":0.1}
{"Action":"run","Package":"m/a","Test":"TestBad"}
{"Action":"output","Package":"m/a","Test":"TestBad","Output":"boom\n"}
{"Action":"fail","Package":"m/a","Test":"TestBad","Elapsed":0.2}
{"Action":"run","Package":"m/a","Test":"TestSub"}
{"Action":"output","Package":"m/a","Test":"TestSub/x","Output":"sub failed\n"}
{"Action":"fail","Package":"m/a","Test":"TestSub/x","Elapsed":0.1}
{"Action":"fail","Package":"m/a","Test":"TestSub","Elapsed":0.1}
{"Action":"fail","Package":"m/a","Elapsed":0.5}
{"Action":"output","Package":"m/b","Output":"build error\n"}
{"Action":"fail","Package":"m/b","Elapsed":0}
`

func TestParseGoTest(t *testing.T) {
	failed, passed := parseGoTest(goJSON)
	if passed != 1 {
		t.Fatalf("passed = %d", passed)
	}
	var steps []string
	for _, c := range failed {
		steps = append(steps, c.Step)
	}
	want := "m/a TestBad|m/a TestSub/x|m/b (package)"
	if got := strings.Join(steps, "|"); got != want {
		t.Fatalf("steps = %s, want %s", got, want)
	}
	if !strings.Contains(failed[0].Output, "boom") {
		t.Fatalf("output = %q", failed[0].Output)
	}
}

func TestParseCargoFailures(t *testing.T) {
	out := "     Running unittests src/lib.rs (target/debug/deps/x-1)\ntest a::ok ... ok\ntest a::bad ... FAILED\n\nfailures:\n    a::bad\n"
	res := parseCargoFailures(out)
	if len(res) != 1 || res[0].Step != "unittests src/lib.rs a::bad" || !strings.Contains(res[0].Output, "failures:") {
		t.Fatalf("res = %+v", res)
	}
}

func TestParsePlaywright(t *testing.T) {
	js := `{"suites":[{"title":"x.spec.ts","specs":[
	 {"title":"Findings: list and detail","file":"findings.spec.ts","tests":[{"results":[{"status":"passed","duration":5}]}]},
	 {"title":"BOM: opens","file":"bom.spec.ts","tests":[{"results":[{"status":"timedOut","duration":120000,"error":{"message":"waiting"},
	   "attachments":[{"name":"screenshot","path":"/s/bom.png","contentType":"image/png"}]}]}]}]}]}`
	checks, err := ParsePlaywright([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Check{}
	for _, c := range checks {
		got[c.Screen] = c
	}
	if len(checks) != len(Screens) {
		t.Fatalf("len = %d", len(checks))
	}
	if got["Findings"].Status != StatusPassed {
		t.Fatalf("findings: %+v", got["Findings"])
	}
	if b := got["BOM"]; b.Status != StatusFailed || b.Cause != "timeout" || b.Screenshot != "/s/bom.png" {
		t.Fatalf("bom: %+v", b)
	}
	if s := got["Sessions"]; s.Status != StatusFailed || s.Cause != "not-run" {
		t.Fatalf("sessions: %+v", s)
	}
}

func TestServerEnvDropsEndpointsAndProxies(t *testing.T) {
	env := serverEnv([]string{"PATH=/bin", "BELLU_BSKG_URL=http://x", "HTTPS_PROXY=http://p", "HOME=/h"}, "/tmp/h", "/root", "/dist")
	joined := "\n" + strings.Join(env, "\n") + "\n"
	for _, bad := range []string{"BELLU_BSKG_URL", "HTTPS_PROXY", "HOME=/h\n"} {
		if strings.Contains(joined, bad) {
			t.Errorf("env still has %s", bad)
		}
	}
	for _, good := range []string{"PATH=/bin", "HOME=/tmp/h", "BELLU_PARITY_PROVIDER=fake", "BELLU_WEB_DIST=/dist"} {
		if !strings.Contains(joined, "\n"+good+"\n") {
			t.Errorf("env lacks %s", good)
		}
	}
}

func TestMarkdownListsFailures(t *testing.T) {
	rep := BuildReport([]Check{
		{Group: GroupGo, Step: "m/a TestBad", Status: StatusFailed, Output: "boom"},
		{Group: GroupBrowser, Screen: "BOM", Step: "BOM: opens", Status: StatusFailed, Cause: "timeout", Screenshot: "/s/bom.png"},
	}, time.Now(), time.Second)
	md := rep.Markdown()
	for _, w := range []string{"NOT AT PARITY", "go-tests: m/a TestBad", "boom", "screen BOM: BOM: opens", "timeout", "/s/bom.png"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown lacks %q", w)
		}
	}
}

// Feature: bellu-code-clean-rebuild, Parity verdict: at parity exactly when every required group has checks and all passed.
// **Validates: Requirements 20.5, 20.6**
func TestVerdictProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var checks []Check
		want := true
		for _, g := range RequiredGroups {
			n := rapid.IntRange(0, 3).Draw(t, "n")
			if n == 0 {
				want = false
			}
			for i := 0; i < n; i++ {
				st := rapid.SampledFrom([]string{StatusPassed, StatusPassed, StatusFailed, StatusSkipped}).Draw(t, "st")
				if st != StatusPassed {
					want = false
				}
				checks = append(checks, Check{Group: g, Step: "s", Status: st})
			}
		}
		if got := BuildReport(checks, time.Now(), 0).AtParity; got != want {
			t.Fatalf("AtParity = %v, want %v", got, want)
		}
	})
}

// fakeRunner fails the commands whose joined text contains a key of fail, and
// records every command it ran.
func fakeRunner(fail map[string]string, ran *[]string) Runner {
	return func(s cmdSpec) cmdResult {
		line := s.Name + " " + strings.Join(s.Args, " ")
		*ran = append(*ran, line)
		for k, out := range fail {
			if strings.Contains(line, k) {
				return cmdResult{Output: out, Err: errors.New("exit status 1")}
			}
		}
		return cmdResult{Output: "--- PASS: TestParityCodeGraph\n--- PASS: TestParityBSKG\n"}
	}
}

func TestRunContinuesAfterFailureAndExitsNonZero(t *testing.T) {
	root := t.TempDir()
	pkg := filepath.Join(root, "web", "packages", "ui")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"scripts":{"typecheck":"tsc","test":"vitest"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// The app build exists, so only the missing server build fails the browser group.
	var ran []string
	r := fakeRunner(map[string]string{"cargo test": "error: boom"}, &ran)
	var so, se bytes.Buffer
	code := run([]string{"-root", root, "-out", filepath.Join(root, "out")}, &so, &se, r)
	if code != 1 {
		t.Fatalf("exit = %d", code)
	}
	last := ran[len(ran)-1]
	if !strings.Contains(last, "namecheck") {
		t.Fatalf("the Name_Check did not run last: %s", last)
	}
	data, err := os.ReadFile(filepath.Join(root, "out", "parity-report.json"))
	if err != nil || !strings.Contains(string(data), `"rust-tests": "failed"`) {
		t.Fatalf("report: %v %s", err, data)
	}
	if _, err := os.Stat(filepath.Join(root, "out", "parity-report.md")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(so.String(), "cargo test --workspace") {
		t.Fatalf("summary lacks the failed check:\n%s", so.String())
	}
}

func TestSkippedGroupFailsRun(t *testing.T) {
	root := t.TempDir()
	var ran []string
	var so, se bytes.Buffer
	skip := strings.Join(RequiredGroups, ",")
	if code := run([]string{"-root", root, "-out", root, "-skip", skip}, &so, &se, fakeRunner(nil, &ran)); code != 1 {
		t.Fatalf("exit = %d", code)
	}
	if len(ran) != 0 {
		t.Fatalf("skipped groups ran: %v", ran)
	}
}

func TestFixtureTestMissingFails(t *testing.T) {
	r := func(cmdSpec) cmdResult { return cmdResult{Output: "ok  \tx\t0.01s [no tests to run]\n"} }
	c := RunFixtureTest(r, "/", GroupCodeGraph, "TestParityCodeGraph")
	if len(c) != 1 || c[0].Status != StatusFailed || c[0].Cause != "not-run" {
		t.Fatalf("%+v", c)
	}
}

func TestBuildBelluScanPlacesBinaryBesideServer(t *testing.T) {
	root, work := t.TempDir(), t.TempDir()
	t.Setenv("CARGO_TARGET_DIR", "")
	var ran []string
	run := func(s cmdSpec) cmdResult {
		ran = append(ran, s.Dir+"|"+s.Name+" "+strings.Join(s.Args, " "))
		rel := filepath.Join(s.Dir, "target", "release")
		_ = os.MkdirAll(rel, 0o755)
		_ = os.WriteFile(filepath.Join(rel, "bellu-scan"), []byte("bin"), 0o644)
		return cmdResult{}
	}
	dst := filepath.Join(work, "bellu-scan")
	if err := buildBelluScan(run, root, dst); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "bellu-scan") + "|cargo build --release -p bellu-scan-cli --bin bellu-scan"; len(ran) != 1 || ran[0] != want {
		t.Fatalf("ran = %v, want %s", ran, want)
	}
	fi, err := os.Stat(dst)
	if err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("binary missing or not executable: %v %v", fi, err)
	}
}

func TestBuildBelluScanReportsBuildFailure(t *testing.T) {
	var ran []string
	err := buildBelluScan(fakeRunner(map[string]string{"cargo build": "error: nope"}, &ran), t.TempDir(), filepath.Join(t.TempDir(), "bellu-scan"))
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v", err)
	}
}
