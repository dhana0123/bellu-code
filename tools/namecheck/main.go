// Command namecheck fails when a git-tracked file path or text content
// contains a forbidden name.
//
// Usage: go run ./tools/namecheck [-root dir]
//
// Output: one line per match ("path:line: matched", or "path:path: matched"
// for a path match), then the exempt paths, the skipped files and the scanned
// file count. Exit 1 on any match, 2 when the file list cannot be read.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("namecheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "git work tree to scan (default: repository containing the working directory)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *root == "" {
		out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
		if err != nil {
			fmt.Fprintln(stderr, "namecheck: not in a git work tree")
			return 2
		}
		*root = strings.TrimSpace(string(out))
	}
	files, err := trackedFiles(*root)
	if err != nil {
		fmt.Fprintln(stderr, "namecheck:", err)
		return 2
	}
	rep, err := Scan(*root, files, CoreRules, ExemptPaths)
	if err != nil {
		fmt.Fprintln(stderr, "namecheck:", err)
		return 2
	}
	extra, err := RunExtraChecks(*root, files, ExtraChecks)
	if err != nil {
		fmt.Fprintln(stderr, "namecheck:", err)
		return 2
	}
	rep.Matches = append(rep.Matches, extra...)
	writeReport(stdout, rep)
	if len(rep.Matches) > 0 {
		return 1
	}
	return 0
}

func writeReport(w io.Writer, rep Report) {
	for _, m := range rep.Matches {
		fmt.Fprintln(w, m)
	}
	fmt.Fprintf(w, "exempt (%d):\n", len(rep.Exempt))
	for _, p := range rep.Exempt {
		fmt.Fprintln(w, "  "+p)
	}
	fmt.Fprintf(w, "skipped (%d):\n", len(rep.Skipped))
	for _, p := range rep.Skipped {
		fmt.Fprintln(w, "  "+p)
	}
	fmt.Fprintf(w, "scanned: %d files\n", rep.Scanned)
	if len(rep.Matches) > 0 {
		fmt.Fprintf(w, "FAIL: %d match(es)\n", len(rep.Matches))
	} else {
		fmt.Fprintln(w, "namecheck OK")
	}
}
