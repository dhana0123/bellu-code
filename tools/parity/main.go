// Command parity runs the Parity_Suite: the four test groups, the browser
// checks against a running Bellu_Server, the code-graph and BSKG fixture checks
// and the Name_Check. It runs every check without stopping at the first
// failure, writes parity-report.json and parity-report.md, and exits 0 only
// when every check passed.
//
// Usage: go run ./tools/parity [-root dir] [-out dir] [-skip group,...] [-go-test-flags "..."]
//
// -skip marks the named groups as skipped. A skipped group is a failure, so the
// flag exists to shorten local runs, not to reach parity.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, execRunner))
}

func run(args []string, stdout, stderr io.Writer, runner Runner) int {
	fs := flag.NewFlagSet("parity", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "New_Project root (default: current directory)")
	out := fs.String("out", "", "directory for the reports (default: root)")
	skip := fs.String("skip", "", "comma separated groups to skip (a skipped group fails the run)")
	goFlags := fs.String("go-test-flags", "", "extra flags for go test, for example \"-p 1\"")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *root == "" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(stderr, "parity:", err)
			return 2
		}
		*root = wd
	}
	if abs, err := filepath.Abs(*root); err == nil {
		*root = abs // child processes run in other directories
	}
	if *out == "" {
		*out = *root
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(stderr, "parity:", err)
		return 2
	}
	skipped := map[string]bool{}
	for _, g := range strings.Split(*skip, ",") {
		if g = strings.TrimSpace(g); g != "" {
			skipped[g] = true
		}
	}
	work, err := os.MkdirTemp("", "parity")
	if err != nil {
		fmt.Fprintln(stderr, "parity:", err)
		return 2
	}
	defer os.RemoveAll(work)

	started := time.Now()
	var checks []Check
	// step runs one group unless it is skipped; progress goes to stderr.
	step := func(group string, f func() []Check) {
		if skipped[group] {
			checks = append(checks, Check{Group: group, Step: "skipped by -skip", Status: StatusSkipped, Cause: "skipped"})
			return
		}
		fmt.Fprintf(stderr, "parity: %s ...\n", group)
		res := f()
		checks = append(checks, res...)
		bad := 0
		for _, c := range res {
			if c.Status != StatusPassed {
				bad++
			}
		}
		fmt.Fprintf(stderr, "parity: %s: %d check(s), %d not passed\n", group, len(res), bad)
	}

	step(GroupGo, func() []Check { return RunGoTests(runner, *root, strings.Fields(*goFlags)) })
	step(GroupRust, func() []Check { return RunRustTests(runner, *root) })
	step(GroupTypecheck, func() []Check { return RunTSScript(runner, *root, GroupTypecheck, "typecheck") })
	step(GroupTSUnit, func() []Check { return RunTSScript(runner, *root, GroupTSUnit, "test") })

	step(GroupBrowser, func() []Check {
		dist, err := ensureAppBuild(runner, *root)
		if err != nil {
			return allBrowserFailed("build the app", "not-run", err.Error())
		}
		srv, serr := StartServer(runner, *root, work, dist, 60*time.Second)
		defer srv.Stop()
		res := RunBrowserChecks(runner, *root, work, filepath.Join(*out, "parity-screenshots"), srv, serr)
		if serr == nil {
			for i := range res {
				if res[i].Status != StatusPassed {
					res[i].Output = tail(res[i].Output+"\n--- server log ---\n"+srv.Logs(), maxOutput)
				}
			}
		}
		return res
	})
	step(GroupCodeGraph, func() []Check { return RunFixtureTest(runner, *root, GroupCodeGraph, "TestParityCodeGraph") })
	step(GroupBSKG, func() []Check { return RunFixtureTest(runner, *root, GroupBSKG, "TestParityBSKG") })
	step(GroupNameCheck, func() []Check { return RunNameCheck(runner, *root) })

	rep := BuildReport(checks, started, time.Since(started))
	jsonPath := filepath.Join(*out, "parity-report.json")
	mdPath := filepath.Join(*out, "parity-report.md")
	if err := rep.WriteJSON(jsonPath); err != nil {
		fmt.Fprintln(stderr, "parity:", err)
		return 2
	}
	md := rep.Markdown()
	if err := os.WriteFile(mdPath, []byte(md), 0o644); err != nil {
		fmt.Fprintln(stderr, "parity:", err)
		return 2
	}
	fmt.Fprint(stdout, md)
	fmt.Fprintf(stdout, "\nreports: %s, %s\n", jsonPath, mdPath)
	if !rep.AtParity {
		return 1
	}
	return 0
}

// ensureAppBuild returns the directory the server serves the app from, building
// it first when it does not exist.
func ensureAppBuild(runner Runner, root string) (string, error) {
	dist := filepath.Join(root, "web", "packages", "app", "dist")
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err == nil {
		return dist, nil
	}
	r := runner(cmdSpec{Dir: filepath.Join(root, "web"), Name: "pnpm", Args: []string{"--filter", "@bellucode/app", "run", "build"}, Timeout: 20 * time.Minute})
	if r.Err != nil {
		return "", fmt.Errorf("pnpm build of the app failed: %v\n%s", r.Err, tail(r.Output, maxOutput))
	}
	return dist, nil
}
