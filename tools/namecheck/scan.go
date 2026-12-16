package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Match is one finding. Line is 0 for a path match.
type Match struct {
	Path    string
	Line    int
	Matched string // text as written in the path or file
}

func (m Match) String() string {
	if m.Line == 0 {
		return fmt.Sprintf("%s:path: %s", m.Path, m.Matched)
	}
	return fmt.Sprintf("%s:%d: %s", m.Path, m.Line, m.Matched)
}

// Report is the result of one scan.
type Report struct {
	Matches []Match
	Exempt  []string // exempt paths that are tracked and were not scanned
	Skipped []string // files whose content was not checked (path only)
	Scanned int      // files examined, exempt files excluded
}

// compiled is a Rule ready for matching.
type compiled struct {
	re *regexp.Regexp
}

func compile(rules []Rule) []compiled {
	out := make([]compiled, 0, len(rules))
	for _, r := range rules {
		out = append(out, compiled{regexp.MustCompile("(?i)" + regexp.QuoteMeta(r.Pattern))})
	}
	return out
}

// firstMatches returns, for text, the leftmost-longest-first set of matches:
// each position is reported once, using the earliest rule that matches there
// with the longest text, so overlapping rules do not produce duplicates.
func findAll(rules []compiled, text string) []string {
	type span struct{ start, end int }
	var best []span
	for _, r := range rules {
		for _, loc := range r.re.FindAllStringIndex(text, -1) {
			best = append(best, span{loc[0], loc[1]})
		}
	}
	sort.Slice(best, func(i, j int) bool {
		if best[i].start != best[j].start {
			return best[i].start < best[j].start
		}
		return best[i].end > best[j].end
	})
	var out []string
	last := -1
	for _, s := range best {
		if s.start < last {
			continue
		}
		out = append(out, text[s.start:s.end])
		last = s.end
	}
	return out
}

// Scan checks the tracked files under root against rules.
func Scan(root string, files []string, rules []Rule, exempt []string) (Report, error) {
	var rep Report
	cr := compile(rules)
	ex := map[string]bool{}
	for _, e := range exempt {
		ex[e] = true
	}
	for _, rel := range files {
		if ex[rel] {
			rep.Exempt = append(rep.Exempt, rel)
			continue
		}
		rep.Scanned++
		for _, s := range findAll(cr, rel) {
			rep.Matches = append(rep.Matches, Match{Path: rel, Matched: s})
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(abs)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				rep.Skipped = append(rep.Skipped, rel)
				continue
			}
			return rep, fmt.Errorf("stat %s: %w", rel, err)
		}
		if !info.Mode().IsRegular() {
			rep.Skipped = append(rep.Skipped, rel)
			continue
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return rep, fmt.Errorf("read %s: %w", rel, err)
		}
		if !utf8.Valid(data) {
			rep.Skipped = append(rep.Skipped, rel)
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			for _, s := range findAll(cr, line) {
				rep.Matches = append(rep.Matches, Match{Path: rel, Line: i + 1, Matched: s})
			}
		}
	}
	sort.Strings(rep.Exempt)
	sort.Strings(rep.Skipped)
	return rep, nil
}

// trackedFiles lists git-tracked paths relative to root, slash-separated.
func trackedFiles(root string) ([]string, error) {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	var files []string
	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) > 0 {
			files = append(files, string(f))
		}
	}
	return files, nil
}
