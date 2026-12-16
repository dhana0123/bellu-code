package belluscan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/scanners"
)

// fake writes a bellu-scan stand-in. body runs for `scan`; --version answers
// like the real binary. The script records its argv and environment next to
// itself (argv.log, env.log) and appends a line to runs.log per scan.
func fake(t *testing.T, body string) (bin, dir string) {
	t.Helper()
	dir = t.TempDir()
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "bellu-scan 0.1.0 (rule pack 2025.1.0)"; exit 0; fi
D="` + dir + `"
echo "$@" > "$D/argv.log"
env > "$D/env.log"
echo run >> "$D/runs.log"
` + body
	bin = filepath.Join(dir, "bellu-scan")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, dir
}

func fixturePath(name string) string { return filepath.Join("testdata", name) }

func catFull() string { return "cat '" + mustAbs(fixturePath("full_report.json")) + "'\n" }

func mustAbs(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		panic(err)
	}
	return a
}

func newCo(t *testing.T, bin string, mod func(*Options)) *Coordinator {
	t.Helper()
	no := false
	o := Options{
		Binary: func() (string, error) { return bin, nil },
		RunDir: filepath.Join(t.TempDir(), "run"),
		Kinds: []scanners.Kind{scanners.KindSecret, scanners.KindCode, scanners.KindSBOM, scanners.KindMisconfiguration,
			scanners.KindVulnerability, scanners.KindAIInventory},
		IsolateNet: &no,
		Offline:    true, // no proxy, no network in unit tests
	}
	if mod != nil {
		mod(&o)
	}
	c, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestArgvAndEnvShape(t *testing.T) {
	t.Setenv("BELLUD_SECRET_TOKEN", "hunter2-do-not-leak")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws-do-not-leak")
	bin, dir := fake(t, catFull())
	root := t.TempDir()
	c := newCo(t, bin, func(o *Options) {
		o.BSKGURL = "https://bskg.example.test"
		o.BSKGKey = func() string { return "KEY-123456" }
		o.DisableOSVFallback = true
	})
	rep, err := c.Scan(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Tool.Version != "0.1.0" {
		t.Fatalf("tool %+v", rep.Tool)
	}
	argv := strings.Fields(readFile(t, filepath.Join(dir, "argv.log")))
	want := []string{"scan", "--format", "json", "--engines", "ai,code,crypto,iac,sbom,secrets,vuln",
		"--no-osv-fallback", "--offline", "--", root}
	if strings.Join(argv, " ") != strings.Join(want, " ") {
		t.Fatalf("argv\n got %v\nwant %v", argv, want)
	}
	for _, a := range argv {
		if strings.Contains(a, "fail-on") || strings.Contains(a, "KEY-123456") {
			t.Fatalf("forbidden argv element %q", a)
		}
	}
	env := readFile(t, filepath.Join(dir, "env.log"))
	if strings.Contains(env, "hunter2") || strings.Contains(env, "aws-do-not-leak") {
		t.Fatalf("parent secret leaked into child env:\n%s", env)
	}
	if !strings.Contains(env, "BELLU_SCAN_BSKG_KEY=KEY-123456") || !strings.Contains(env, "BELLU_SCAN_BSKG_URL=https://bskg.example.test") {
		t.Fatalf("bskg env missing:\n%s", env)
	}
	allowed := map[string]bool{"PATH": true, "HOME": true, "TMPDIR": true, "LANG": true, "NO_COLOR": true, "PWD": true, "SHLVL": true, "_": true, "OLDPWD": true}
	for _, l := range strings.Split(strings.TrimSpace(env), "\n") {
		k, _, _ := strings.Cut(l, "=")
		if !allowed[k] && !strings.HasPrefix(k, "BELLU_SCAN_") {
			t.Errorf("unexpected env var %q", k)
		}
	}
}

func TestMissingKeyRecordsWarning(t *testing.T) {
	bin, _ := fake(t, catFull())
	c := newCo(t, bin, func(o *Options) { o.BSKGURL = "https://bskg.example.test" })
	rep, err := c.Scan(context.Background(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	ws := rep.takeWarnings()
	found := false
	for _, w := range ws {
		found = found || strings.Contains(w, "no BSKG API key")
	}
	if !found {
		t.Fatalf("no key warning in %v", ws)
	}
}

func TestSingleFlightPerRoot(t *testing.T) {
	bin, dir := fake(t, "sleep 0.4\n"+catFull())
	c := newCo(t, bin, nil)
	rootA, rootB := t.TempDir(), t.TempDir()
	var wg sync.WaitGroup
	reps := make([]*Report, 6)
	for i := range reps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rootA
			if i == 5 {
				r = rootB
			}
			rep, err := c.Scan(context.Background(), r, false)
			if err != nil {
				t.Error(err)
			}
			reps[i] = rep
		}()
	}
	wg.Wait()
	if n := strings.Count(readFile(t, filepath.Join(dir, "runs.log")), "run"); n != 2 {
		t.Fatalf("runs = %d, want 2 (one per root)", n)
	}
	for i := 1; i < 5; i++ {
		if reps[i] != reps[0] {
			t.Fatalf("callers of one root got different reports")
		}
	}
	// Within the reuse window a later caller shares the report; force reruns.
	if r, _ := c.Scan(context.Background(), rootA, false); r != reps[0] {
		t.Fatal("fresh report not reused")
	}
	if r, _ := c.Scan(context.Background(), rootA, true); r == reps[0] {
		t.Fatal("force reused the report")
	}
	if n := strings.Count(readFile(t, filepath.Join(dir, "runs.log")), "run"); n != 3 {
		t.Fatalf("runs = %d, want 3", n)
	}
}

func TestReuseDisabledRunsAgain(t *testing.T) {
	bin, dir := fake(t, catFull())
	c := newCo(t, bin, func(o *Options) { o.ReuseWindow = -1 })
	root := t.TempDir()
	for i := 0; i < 2; i++ {
		if _, err := c.Scan(context.Background(), root, false); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(readFile(t, filepath.Join(dir, "runs.log")), "run"); n != 2 {
		t.Fatalf("runs = %d, want 2", n)
	}
}

func runErr(t *testing.T, err error) *RunError {
	t.Helper()
	var re *RunError
	if !errors.As(err, &re) {
		t.Fatalf("want *RunError, got %v", err)
	}
	return re
}

func TestExitCodes(t *testing.T) {
	// 0 and 1 both complete (Req 32.11).
	for _, code := range []int{0, 1} {
		bin, _ := fake(t, catFull()+fmt.Sprintf("exit %d\n", code))
		if _, err := newCo(t, bin, nil).Scan(context.Background(), t.TempDir(), false); err != nil {
			t.Fatalf("exit %d: %v", code, err)
		}
	}
	// 2 and 3 fail with the scrubbed stderr excerpt (Req 32.12, 32.18).
	for _, code := range []int{2, 3} {
		bin, _ := fake(t, `echo "bad flag, key=$BELLU_SCAN_BSKG_KEY at $PWD" >&2`+"\n"+fmt.Sprintf("exit %d\n", code))
		c := newCo(t, bin, func(o *Options) {
			o.BSKGURL = "https://bskg.example.test"
			o.BSKGKey = func() string { return "KEY-123456" }
		})
		_, err := c.Scan(context.Background(), t.TempDir(), false)
		re := runErr(t, err)
		if re.Reason != ReasonScannerError || !strings.Contains(re.Msg, fmt.Sprintf("exit status %d", code)) {
			t.Fatalf("exit %d: %+v", code, re)
		}
		if strings.Contains(err.Error(), "KEY-123456") {
			t.Fatalf("key leaked in %q", err)
		}
	}
}

func TestUnparseableAndUnsupportedSchema(t *testing.T) {
	bin, _ := fake(t, "echo 'not json'\n")
	_, err := newCo(t, bin, nil).Scan(context.Background(), t.TempDir(), false)
	if re := runErr(t, err); re.Reason != ReasonUnparseable {
		t.Fatalf("%+v", re)
	}
	bin, _ = fake(t, `echo '{"schema_version":"2.0","something":"new"}'`+"\n")
	_, err = newCo(t, bin, nil).Scan(context.Background(), t.TempDir(), false)
	if re := runErr(t, err); re.Reason != ReasonUnsupportedSchema || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("%+v", re)
	}
	// A newer minor with extra fields is accepted.
	bin, _ = fake(t, `echo '{"schema_version":"1.7","tool":{"name":"bellu-scan","version":"9","rule_pack_version":"x"},"target":"t","findings":[],"suppressed":[],"skipped":[],"warnings":[],"engines":[],"packages":[],"dependencies":[],"future":{"a":1}}'`+"\n")
	if _, err = newCo(t, bin, nil).Scan(context.Background(), t.TempDir(), false); err != nil {
		t.Fatal(err)
	}
}

func TestTimeoutKillsProcessGroup(t *testing.T) {
	bin, dir := fake(t, `(sleep 30; echo orphan > "$D/orphan.log") &`+"\nsleep 30\n")
	c := newCo(t, bin, func(o *Options) { o.Timeout = 300 * time.Millisecond })
	start := time.Now()
	_, err := c.Scan(context.Background(), t.TempDir(), false)
	if re := runErr(t, err); re.Reason != ReasonTimeout {
		t.Fatalf("%+v", re)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("timeout took %s", time.Since(start))
	}
	if _, err := os.Stat(filepath.Join(dir, "orphan.log")); err == nil {
		t.Fatal("background child ran to completion")
	}
}

func TestOutputCapKillsProcessGroup(t *testing.T) {
	bin, _ := fake(t, "yes 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx'\n")
	c := newCo(t, bin, func(o *Options) { o.OutputCap = 4096; o.Timeout = 20 * time.Second })
	start := time.Now()
	_, err := c.Scan(context.Background(), t.TempDir(), false)
	if re := runErr(t, err); re.Reason != ReasonOutputCap {
		t.Fatalf("%+v", re)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("cap took %s", time.Since(start))
	}
}

func TestUnavailableBinary(t *testing.T) {
	c := newCo(t, "", func(o *Options) {
		o.Binary = func() (string, error) { return "", errors.New("not found") }
	})
	if err := c.Available(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Available: %v", err)
	}
	_, err := c.Scan(context.Background(), t.TempDir(), false)
	if re := runErr(t, err); re.Reason != ReasonUnavailable || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("%+v", re)
	}
	if _, _, ok := c.Version(); ok {
		t.Fatal("version of a missing binary")
	}
}

func TestCancelledCallerStopsRun(t *testing.T) {
	bin, dir := fake(t, "sleep 30\n")
	c := newCo(t, bin, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := c.Scan(ctx, t.TempDir(), false); done <- err }()
	for i := 0; i < 100; i++ { // wait until the child started
		if _, err := os.Stat(filepath.Join(dir, "runs.log")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Scan did not return after cancel")
	}
}

func TestVersion(t *testing.T) {
	bin, _ := fake(t, catFull())
	tool, pack, ok := newCo(t, bin, nil).Version()
	if !ok || tool != "0.1.0" || pack != "2025.1.0" {
		t.Fatalf("%q %q %v", tool, pack, ok)
	}
}

// With a network namespace requested the run either works or fails as a whole
// (Req 32.3 all-or-nothing); it never runs without isolation.
func TestNetIsolationIsAllOrNothing(t *testing.T) {
	bin, _ := fake(t, catFull())
	yes := true
	c := newCo(t, bin, func(o *Options) { o.IsolateNet = &yes })
	_, err := c.Scan(context.Background(), t.TempDir(), false)
	if err == nil {
		return // namespaces available here
	}
	if re := runErr(t, err); re.Reason != ReasonNetIsolation {
		t.Fatalf("want %s, got %+v", ReasonNetIsolation, re)
	}
}

func TestScanModesArgvCacheAndPartial(t *testing.T) {
	bin, dir := fake(t, catFull())
	root := t.TempDir()
	baseline := filepath.Join(t.TempDir(), "base.json")
	if err := os.WriteFile(baseline, []byte(`{"version":1,"stable_ids":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newCo(t, bin, func(o *Options) { o.ReuseWindow = -1 })
	ctx := context.Background()
	argv := func() string { return readFile(t, filepath.Join(dir, "argv.log")) }
	home := func() string {
		for _, l := range strings.Split(readFile(t, filepath.Join(dir, "env.log")), "\n") {
			if v, ok := strings.CutPrefix(l, "HOME="); ok {
				return v
			}
		}
		return ""
	}

	rep, err := c.ScanWith(ctx, root, ScanOptions{Mode: ModeIncremental})
	if err != nil || rep.Partial() || rep.Mode() != ModeIncremental || !strings.Contains(argv(), "--incremental") {
		t.Fatalf("incremental: %v partial=%v mode=%s argv=%s", err, rep != nil && rep.Partial(), rep.Mode(), argv())
	}
	h1 := home()
	rep, err = c.ScanWith(ctx, root, ScanOptions{Mode: ModeDiff, Ref: "origin/main", Baseline: baseline})
	if err != nil || !rep.Partial() || rep.Mode() != ModeDiff ||
		!strings.Contains(argv(), "--diff=origin/main") || !strings.Contains(argv(), "--baseline="+baseline) {
		t.Fatalf("diff: %v argv=%s", err, argv())
	}
	if h2 := home(); h1 == "" || h1 != h2 || !strings.HasPrefix(h1, c.o.RunDir) {
		t.Fatalf("file cache home is not stable under the run dir: %q then %q", h1, h2)
	}
	rep, err = c.ScanWith(ctx, root, ScanOptions{Mode: ModeStaged})
	if err != nil || !rep.Partial() || !strings.Contains(argv(), "--staged") {
		t.Fatalf("staged: %v argv=%s", err, argv())
	}
	rep, err = c.Scan(ctx, root, false)
	if err != nil || rep.Partial() || rep.Mode() != ModeFull || strings.Contains(argv(), "--diff") || strings.Contains(argv(), "--incremental") {
		t.Fatalf("full: %v argv=%s", err, argv())
	}
	// Baseline alone also leaves findings out.
	if rep, err = c.ScanWith(ctx, root, ScanOptions{Baseline: baseline}); err != nil || !rep.Partial() {
		t.Fatalf("baseline: %v", err)
	}
	if _, err := c.ScanWith(ctx, root, ScanOptions{Mode: "bogus"}); err == nil {
		t.Fatal("unknown mode accepted")
	}
	// The home is a persistent directory until the root is forgotten.
	if _, err := os.Stat(h1); err != nil {
		t.Fatal(err)
	}
	if err := c.Forget(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(h1); !os.IsNotExist(err) {
		t.Fatalf("cache dir survived Forget: %v", err)
	}
}

func TestAdapterPartialFollowsTheRun(t *testing.T) {
	bin, _ := fake(t, catFull())
	root := t.TempDir()
	c := newCo(t, bin, func(o *Options) { o.ReuseWindow = -1 })
	a, err := NewAdapter(c, scanners.KindCode, AdapterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	tg := scanners.Target{Type: scanners.TargetRepository, ID: "r1", Path: root}
	if a.Partial(tg) {
		t.Fatal("partial before any run")
	}
	// A diff run by the project service, joined by the adapter.
	c.o.ReuseWindow = time.Minute
	if _, err := c.ScanWith(context.Background(), root, ScanOptions{Mode: ModeDiff, Ref: "main"}); err != nil {
		t.Fatal(err)
	}
	_ = a.Run(context.Background(), tg, &recSink{})
	if !a.Partial(tg) {
		t.Fatal("adapter did not report the joined diff run as partial")
	}
	if _, err := c.ScanWith(context.Background(), root, ScanOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	_ = a.Run(context.Background(), tg, &recSink{})
	if a.Partial(tg) {
		t.Fatal("full run still reported as partial")
	}
}

// The secrets engine scans git history only for a git root on full and
// incremental runs, so a plain directory or a partial run never exits 2 for
// a missing repository (task 21.34).
func TestGitHistoryArgv(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	bin, dir := fake(t, catFull())
	argv := func() string { return readFile(t, filepath.Join(dir, "argv.log")) }
	ctx := context.Background()
	plain, repo := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	c := newCo(t, bin, func(o *Options) { o.ReuseWindow = -1; o.GitHistory = true })
	for _, tc := range []struct {
		root string
		opts ScanOptions
		want bool
	}{
		{repo, ScanOptions{}, true},
		{repo, ScanOptions{Mode: ModeIncremental}, true},
		{repo, ScanOptions{Mode: ModeStaged}, false},
		{repo, ScanOptions{Mode: ModeDiff, Ref: "main"}, false},
		{plain, ScanOptions{}, false},
	} {
		if _, err := c.ScanWith(ctx, tc.root, tc.opts); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(argv(), "--git-history"); got != tc.want {
			t.Errorf("root=%s opts=%+v: --git-history=%v, want %v (argv %s)", tc.root, tc.opts, got, tc.want, argv())
		}
	}
	// Without the secret Kind there is no history scan.
	off := newCo(t, bin, func(o *Options) {
		o.ReuseWindow = -1
		o.GitHistory = true
		o.Kinds = []scanners.Kind{scanners.KindCode}
	})
	if _, err := off.Scan(ctx, repo, false); err != nil || strings.Contains(argv(), "--git-history") {
		t.Fatalf("code only: %v argv=%s", err, argv())
	}
}

// progressFake is a bellu-scan stand-in whose `scan --help` lists --progress
// when help is true, and whose scan writes body's fd 3 output.
func progressFake(t *testing.T, help bool, body string) (bin, dir string) {
	t.Helper()
	dir = t.TempDir()
	h := "scan [OPTIONS]"
	if help {
		h += " --progress"
	}
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "bellu-scan 0.1.0 (rule pack 2025.1.0)"; exit 0; fi
if [ "$2" = "--help" ]; then echo "` + h + `"; exit 0; fi
D="` + dir + `"
echo "$@" > "$D/argv.log"
` + body
	bin = filepath.Join(dir, "bellu-scan")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, dir
}

func TestProgressFd3(t *testing.T) {
	body := `{
echo '{"schema_version":1,"type":"progress","ts":"2025-01-01T00:00:00Z","percent":10}'
echo 'this is not json'
echo '{"schema_version":1,"type":"event","ts":"2025-01-01T00:00:01Z","event":{"kind":"engine_start","engine":"code"}}'
echo '{"schema_version":1,"type":"progress","ts":"2025-01-01T00:00:02Z","percent":100}'
} >&3
` + catFull()
	bin, dir := progressFake(t, true, body)
	root := t.TempDir()
	var mu sync.Mutex
	var ids []string
	var got []ProgressLine
	c := newCo(t, bin, func(o *Options) {
		o.OnProgress = func(id string, l ProgressLine) {
			mu.Lock()
			defer mu.Unlock()
			ids = append(ids, id)
			got = append(got, l)
		}
	})
	if _, err := c.Scan(context.Background(), root, false); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 || got[0].Percent == nil || *got[0].Percent != 10 || got[1].Event == nil || *got[2].Percent != 100 {
		t.Fatalf("progress calls: %+v", got)
	}
	if want, _ := cleanRoot(root); ids[0] != want {
		t.Fatalf("scan id %q want %q", ids[0], want)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "argv.log")), "--progress --") {
		t.Fatalf("argv lacks --progress: %s", readFile(t, filepath.Join(dir, "argv.log")))
	}
}

func TestProgressUnsupportedRunsWithoutFlag(t *testing.T) {
	bin, dir := progressFake(t, false, catFull())
	called := false
	c := newCo(t, bin, func(o *Options) { o.OnProgress = func(string, ProgressLine) { called = true } })
	if _, err := c.Scan(context.Background(), t.TempDir(), false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readFile(t, filepath.Join(dir, "argv.log")), "--progress") || called {
		t.Fatal("ran with --progress on a CLI without it")
	}
}

func TestProgressMissingTerminalLineStillSucceeds(t *testing.T) {
	bin, _ := progressFake(t, true, `echo '{"schema_version":1,"type":"progress","ts":"t","percent":40}' >&3`+"\n"+catFull()+"exit 1\n")
	last := -1
	c := newCo(t, bin, func(o *Options) {
		o.OnProgress = func(_ string, l ProgressLine) { last = *l.Percent }
	})
	if _, err := c.Scan(context.Background(), t.TempDir(), false); err != nil {
		t.Fatal(err)
	}
	if last != 40 {
		t.Fatalf("last percent %d", last)
	}
}
