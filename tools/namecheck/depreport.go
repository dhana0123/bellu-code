package main

import (
	"fmt"
	"strings"
)

const (
	depReportPath = "docs/dependency-report.md"
	depListPath   = "tools/namecheck/reference-deps.txt"
	droppedNote   = "dropped"
)

// reportEntry is one table row of the dependency report.
type reportEntry struct {
	line        int
	dependent   string
	replacement string
	reason      string
}

func cleanCell(s string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "`"))
}

// parseDepList returns the names in reference-deps.txt with their line
// numbers. Blank lines and lines starting with # are ignored.
func parseDepList(text string) (names []string, lines []int) {
	for i, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		names = append(names, l)
		lines = append(lines, i+1)
	}
	return names, lines
}

// parseDepReport reads the table rows of the report. A row is a line of four
// pipe-separated cells whose first cell is the dependency name in backticks.
func parseDepReport(text string) map[string]reportEntry {
	out := map[string]reportEntry{}
	for i, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "|") || !strings.HasSuffix(l, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(l, "|"), "|")
		first := strings.TrimSpace(cells[0])
		if !strings.HasPrefix(first, "`") || !strings.HasSuffix(first, "`") {
			continue
		}
		e := reportEntry{line: i + 1}
		if len(cells) > 1 {
			e.dependent = cleanCell(cells[1])
		}
		if len(cells) > 2 {
			e.replacement = cleanCell(cells[2])
		}
		if len(cells) > 3 {
			e.reason = cleanCell(cells[3])
		}
		name := cleanCell(first)
		if _, dup := out[name]; !dup {
			out[name] = e
		}
	}
	return out
}

// CheckDependencyReport requires docs/dependency-report.md to hold one
// complete entry for every name in tools/namecheck/reference-deps.txt: the
// Reference_Repo dependent, and a replacement or "dropped" with a reason
// (Requirements 4.4 to 4.7). Each missing or incomplete entry is named.
func CheckDependencyReport(root string, files []string) ([]Match, error) {
	tracked := map[string]bool{}
	for _, f := range files {
		tracked[f] = true
	}
	if !tracked[depListPath] {
		return []Match{{Path: depListPath, Matched: "dependency list is not tracked"}}, nil
	}
	list, _ := readText(root, depListPath)
	names, lines := parseDepList(list)
	if !tracked[depReportPath] {
		return []Match{{Path: depReportPath, Matched: "dependency report is not tracked"}}, nil
	}
	report, ok := readText(root, depReportPath)
	if !ok {
		return []Match{{Path: depReportPath, Matched: "dependency report is not readable"}}, nil
	}
	entries := parseDepReport(report)
	var out []Match
	for i, name := range names {
		e, found := entries[name]
		if !found {
			out = append(out, Match{Path: depReportPath, Line: 1,
				Matched: fmt.Sprintf("missing entry for %s (listed at %s:%d)", name, depListPath, lines[i])})
			continue
		}
		var problems []string
		if e.dependent == "" {
			problems = append(problems, "no Reference_Repo dependent")
		}
		if e.replacement == "" {
			problems = append(problems, `no replacement or "dropped"`)
		} else if strings.EqualFold(e.replacement, droppedNote) && e.reason == "" {
			problems = append(problems, "dropped without a reason")
		}
		if len(problems) > 0 {
			out = append(out, Match{Path: depReportPath, Line: e.line,
				Matched: fmt.Sprintf("incomplete entry for %s: %s", name, strings.Join(problems, ", "))})
		}
	}
	return out, nil
}
