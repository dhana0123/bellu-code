package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// cmdSpec describes one command to run.
type cmdSpec struct {
	Dir     string
	Env     []string // appended to the inherited environment
	Name    string
	Args    []string
	Timeout time.Duration
}

// cmdResult is what a command produced. Err is non-nil for a non-zero exit, a
// start failure or a timeout.
type cmdResult struct {
	Output   string
	Err      error
	TimedOut bool
	Took     time.Duration
}

// Runner runs commands. Tests replace it.
type Runner func(cmdSpec) cmdResult

// execRunner runs the command with its stdout and stderr captured together.
func execRunner(s cmdSpec) cmdResult {
	ctx := context.Background()
	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, s.Name, s.Args...)
	cmd.Dir = s.Dir
	cmd.Env = append(os.Environ(), s.Env...)
	cmd.WaitDelay = 5 * time.Second
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	start := time.Now()
	err := cmd.Run()
	return cmdResult{Output: buf.String(), Err: err, TimedOut: ctx.Err() == context.DeadlineExceeded, Took: time.Since(start)}
}

func result(group, step string, r cmdResult, okMsg string) Check {
	c := Check{Group: group, Step: step, Status: StatusPassed, DurationMs: r.Took.Milliseconds()}
	if r.Err != nil {
		c.Status = StatusFailed
		c.Output = tail(r.Output+"\n"+r.Err.Error(), maxOutput)
		if r.TimedOut {
			c.Cause = "timeout"
		}
	} else if okMsg != "" {
		c.Output = okMsg
	}
	return c
}

// goTestEvent is one line of `go test -json`.
type goTestEvent struct {
	Action  string
	Package string
	Test    string
	Output  string
	Elapsed float64
}

// parseGoTest turns `go test -json` output into checks. Each failed leaf test
// becomes a failed check with its output; a package that fails without a failed
// test (build error, panic, timeout) becomes one failed check. With no failure,
// one passed check records the number of tests.
func parseGoTest(out string) (failed []Check, passed int) {
	type key struct{ pkg, test string }
	outputs := map[key]*strings.Builder{}
	status := map[key]string{}
	elapsed := map[key]float64{}
	var order []key
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var ev goTestEvent
		if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.Package == "" {
			continue
		}
		k := key{ev.Package, ev.Test}
		if ev.Action == "output" {
			if outputs[k] == nil {
				outputs[k] = &strings.Builder{}
				order = append(order, k)
			}
			outputs[k].WriteString(ev.Output)
		}
		switch ev.Action {
		case "pass", "fail", "skip":
			status[k] = ev.Action
			elapsed[k] = ev.Elapsed
		}
	}
	failedTests := map[key]bool{}
	for k, st := range status {
		if st == "fail" && k.test != "" {
			failedTests[k] = true
		}
		if st == "pass" && k.test != "" {
			passed++
		}
	}
	hasFailedChild := func(k key) bool {
		for o := range failedTests {
			if o.pkg == k.pkg && strings.HasPrefix(o.test, k.test+"/") {
				return true
			}
		}
		return false
	}
	var keys []key
	for k, st := range status {
		if st == "fail" {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].pkg != keys[j].pkg {
			return keys[i].pkg < keys[j].pkg
		}
		return keys[i].test < keys[j].test
	})
	pkgHasFailedTest := map[string]bool{}
	for k := range failedTests {
		pkgHasFailedTest[k.pkg] = true
	}
	for _, k := range keys {
		var text string
		if b := outputs[k]; b != nil {
			text = b.String()
		}
		c := Check{Group: GroupGo, Status: StatusFailed, DurationMs: int64(elapsed[k] * 1000)}
		switch {
		case k.test != "":
			if hasFailedChild(k) {
				continue // the failing subtests carry the output
			}
			c.Step = k.pkg + " " + k.test
		case pkgHasFailedTest[k.pkg]:
			continue // the package failed because of its tests
		default:
			c.Step = k.pkg + " (package)"
		}
		c.Output = tail(text, maxOutput)
		failed = append(failed, c)
	}
	return failed, passed
}

// RunGoTests runs every Go test of the module.
func RunGoTests(run Runner, root string, extra []string) []Check {
	args := append([]string{"test", "-json", "-count=1"}, extra...)
	args = append(args, "./...")
	r := run(cmdSpec{Dir: root, Name: "go", Args: args, Timeout: 60 * time.Minute})
	failed, passed := parseGoTest(r.Output)
	if len(failed) > 0 {
		return failed
	}
	if r.Err != nil { // non-zero exit without a parsed failure (cannot build, killed, timed out)
		return []Check{result(GroupGo, "go test ./...", r, "")}
	}
	return []Check{{Group: GroupGo, Step: "go test ./...", Status: StatusPassed, DurationMs: r.Took.Milliseconds(), Output: fmt.Sprintf("%d tests passed", passed)}}
}

// parseCargoFailures returns one failed check per failed test in cargo test
// output. The output of the test target (its failures section) is attached.
func parseCargoFailures(out string) []Check {
	type tgt struct {
		name   string
		lines  []string
		failed []string
	}
	var targets []*tgt
	var cur *tgt
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "Running ") || strings.HasPrefix(t, "Doc-tests ") {
			name := strings.TrimPrefix(strings.TrimPrefix(t, "Running "), "Doc-tests ")
			if i := strings.Index(name, " ("); i >= 0 {
				name = name[:i]
			}
			cur = &tgt{name: name}
			targets = append(targets, cur)
		}
		if cur == nil {
			continue
		}
		cur.lines = append(cur.lines, line)
		if strings.HasPrefix(t, "test ") && strings.HasSuffix(t, " ... FAILED") {
			cur.failed = append(cur.failed, strings.TrimSuffix(strings.TrimPrefix(t, "test "), " ... FAILED"))
		}
	}
	var res []Check
	for _, t := range targets {
		for _, n := range t.failed {
			res = append(res, Check{Group: GroupRust, Step: t.name + " " + n, Status: StatusFailed,
				Output: tail(strings.Join(t.lines, "\n"), maxOutput)})
		}
	}
	return res
}

// RunRustTests runs `cargo test --workspace --no-fail-fast` in bellu-scan.
func RunRustTests(run Runner, root string) []Check {
	r := run(cmdSpec{Dir: filepath.Join(root, "bellu-scan"), Name: "cargo",
		Args: []string{"test", "--workspace", "--no-fail-fast"}, Timeout: 90 * time.Minute})
	if r.Err == nil {
		return []Check{result(GroupRust, "cargo test --workspace", r, "all tests passed")}
	}
	if f := parseCargoFailures(r.Output); len(f) > 0 {
		return f
	}
	return []Check{result(GroupRust, "cargo test --workspace", r, "")}
}

// webPackages lists the directories of the TypeScript packages that define the
// given npm script, in name order.
func webPackages(root, script string) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(root, "web", "packages", "*", "package.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	var dirs []string
	for _, m := range matches {
		data, err := os.ReadFile(m)
		if err != nil {
			return nil, err
		}
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if err := json.Unmarshal(data, &pkg); err != nil {
			return nil, fmt.Errorf("%s: %w", m, err)
		}
		if _, ok := pkg.Scripts[script]; ok {
			dirs = append(dirs, filepath.Dir(m))
		}
	}
	return dirs, nil
}

// RunTSScript runs `pnpm run <script>` in every web package that defines it.
func RunTSScript(run Runner, root, group, script string) []Check {
	dirs, err := webPackages(root, script)
	if err != nil {
		return []Check{{Group: group, Step: "list packages", Status: StatusFailed, Output: err.Error()}}
	}
	if len(dirs) == 0 {
		return []Check{{Group: group, Step: "list packages", Status: StatusFailed, Cause: "not-run", Output: "no web package defines the script " + script}}
	}
	var res []Check
	for _, d := range dirs {
		r := run(cmdSpec{Dir: d, Name: "pnpm", Args: []string{"run", script}, Timeout: 30 * time.Minute})
		res = append(res, result(group, filepath.Base(d)+": pnpm run "+script, r, ""))
	}
	return res
}

// RunFixtureTest runs one fixture check implemented as a Go test of this
// package. The check passes only when the named test ran and passed, so a
// missing test fails instead of passing with "no tests to run".
func RunFixtureTest(run Runner, root, group, test string) []Check {
	r := run(cmdSpec{Dir: root, Name: "go", Args: []string{"test", "-count=1", "-v", "-run", "^" + test + "$", "./tools/parity"}, Timeout: 20 * time.Minute})
	step := test
	if r.Err == nil && !strings.Contains(r.Output, "--- PASS: "+test) {
		return []Check{{Group: group, Step: step, Status: StatusFailed, Cause: "not-run",
			Output: "the test " + test + " did not run or did not pass:\n" + tail(r.Output, maxOutput), DurationMs: r.Took.Milliseconds()}}
	}
	return []Check{result(group, step, r, "")}
}

// RunNameCheck runs the Name_Check tool.
func RunNameCheck(run Runner, root string) []Check {
	r := run(cmdSpec{Dir: root, Name: "go", Args: []string{"run", "./tools/namecheck", "-root", root}, Timeout: 10 * time.Minute})
	return []Check{result(GroupNameCheck, "namecheck", r, lastLine(r.Output))}
}

func lastLine(s string) string {
	s = strings.TrimRight(s, "\n")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}
