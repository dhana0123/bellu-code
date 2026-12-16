package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// Check statuses. Only "passed" counts toward parity: a failed, skipped or
// missing check makes the run "not at parity" (Requirement 20.6).
const (
	StatusPassed  = "passed"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// Group and screen names used in the report.
const (
	GroupGo        = "go-tests"
	GroupRust      = "rust-tests"
	GroupTypecheck = "ts-typecheck"
	GroupTSUnit    = "ts-unit-tests"
	GroupBrowser   = "browser"
	GroupCodeGraph = "codegraph-fixture"
	GroupBSKG      = "bskg-fixture"
	GroupNameCheck = "name-check"
)

// RequiredGroups lists every group that must report at least one passed check
// and no other result, in report order.
var RequiredGroups = []string{GroupGo, GroupRust, GroupTypecheck, GroupTSUnit, GroupBrowser, GroupCodeGraph, GroupBSKG, GroupNameCheck}

// Screens are the Main_Screens, one browser check each (Requirement 20.2).
var Screens = []string{"Sessions", "Findings", "BOM", "Scanners", "Settings"}

// Check is one result. Group is the check group (or, for browser checks, the
// group "browser" with Screen set), Step is the test or step name.
type Check struct {
	Group      string `json:"group"`
	Screen     string `json:"screen,omitempty"`
	Step       string `json:"step"`
	Status     string `json:"status"`
	Cause      string `json:"cause,omitempty"` // "timeout", "not-run", ...
	Output     string `json:"output,omitempty"`
	Screenshot string `json:"screenshot,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// Report is the content of parity-report.json.
type Report struct {
	AtParity   bool              `json:"atParity"`
	StartedAt  time.Time         `json:"startedAt"`
	DurationMs int64             `json:"durationMs"`
	Groups     map[string]string `json:"groups"`
	Checks     []Check           `json:"checks"`
}

// maxOutput bounds the captured output kept per check.
const maxOutput = 16 << 10

// tail keeps the last max bytes of s, cut at a line start.
func tail(s string, max int) string {
	s = strings.TrimRight(s, "\n")
	if len(s) <= max {
		return s
	}
	s = s[len(s)-max:]
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return "...(truncated)\n" + s
}

// BuildReport computes the group results and the parity verdict. A required
// group with no check counts as failed ("did not run").
func BuildReport(checks []Check, started time.Time, took time.Duration) Report {
	groups := map[string]string{}
	for _, g := range RequiredGroups {
		groups[g] = StatusFailed
	}
	seen := map[string]bool{}
	allPassed := map[string]bool{}
	for _, c := range checks {
		if !seen[c.Group] {
			seen[c.Group] = true
			allPassed[c.Group] = true
		}
		if c.Status != StatusPassed {
			allPassed[c.Group] = false
		}
	}
	for g := range seen {
		if allPassed[g] {
			groups[g] = StatusPassed
		} else {
			groups[g] = StatusFailed
		}
	}
	// A required group without checks did not run: record it so the report lists it.
	for _, g := range RequiredGroups {
		if !seen[g] {
			checks = append(checks, Check{Group: g, Step: "group did not run", Status: StatusFailed, Cause: "not-run"})
		}
	}
	at := true
	for _, st := range groups {
		if st != StatusPassed {
			at = false
		}
	}
	return Report{AtParity: at, StartedAt: started.UTC(), DurationMs: took.Milliseconds(), Groups: groups, Checks: checks}
}

// WriteJSON writes the report to path.
func (r Report) WriteJSON(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// Markdown renders the summary: the verdict, one line per group, then every
// failed check with its group or screen, step and captured output.
func (r Report) Markdown() string {
	var b strings.Builder
	verdict := "NOT AT PARITY"
	if r.AtParity {
		verdict = "AT PARITY"
	}
	fmt.Fprintf(&b, "# Parity report: %s\n\n", verdict)
	b.WriteString("| Group | Result | Checks | Failed |\n| --- | --- | --- | --- |\n")
	names := make([]string, 0, len(r.Groups))
	for g := range r.Groups {
		names = append(names, g)
	}
	sort.Strings(names)
	for _, g := range names {
		total, bad := 0, 0
		for _, c := range r.Checks {
			if c.Group == g {
				total++
				if c.Status != StatusPassed {
					bad++
				}
			}
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d |\n", g, r.Groups[g], total, bad)
	}
	var failed []Check
	for _, c := range r.Checks {
		if c.Status != StatusPassed {
			failed = append(failed, c)
		}
	}
	if len(failed) == 0 {
		b.WriteString("\nAll checks passed.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "\n## Failed checks (%d)\n", len(failed))
	for _, c := range failed {
		where := c.Group
		if c.Screen != "" {
			where = "screen " + c.Screen
		}
		fmt.Fprintf(&b, "\n### %s: %s\n\n- status: %s\n", where, c.Step, c.Status)
		if c.Cause != "" {
			fmt.Fprintf(&b, "- cause: %s\n", c.Cause)
		}
		if c.Screenshot != "" {
			fmt.Fprintf(&b, "- screenshot: %s\n", c.Screenshot)
		}
		if c.Output != "" {
			fmt.Fprintf(&b, "\n```\n%s\n```\n", strings.ReplaceAll(c.Output, "```", "'''"))
		}
	}
	return b.String()
}
