package pages

import (
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func genFinding(t *rapid.T, i int) api.Finding {
	pick := func(name string, from []string) string { return rapid.SampledFrom(from).Draw(t, name) }
	f := api.Finding{
		ID:       "f" + strconv.Itoa(i),
		Title:    pick("title", []string{"SQL injection", "Weak hash", "Banner", "Open port"}),
		RuleID:   pick("rule", []string{"r1", "r2"}),
		Severity: pick("sev", []string{"critical", "high", "medium", "low", "info", "weird"}),
		Status:   pick("status", []string{"open", "in_progress", "resolved", "ignored", "accepted_risk", "completed", "odd"}),
		Type:     pick("type", []string{"vuln", "secret"}),
		Category: pick("cat", []string{"deps", "code"}),
		Source:   pick("src", []string{"trivy", "bellu-scan"}),
		AssetID:  pick("asset", []string{"a1", "a2"}),
	}
	for _, e := range []api.Evidence{
		{Kind: "package", Ref: pick("purl", []string{"pkg:npm/x@1", "pkg:pypi/y@2", "pkg:npm/z@3"})},
		{Kind: "file", Ref: pick("file", []string{"src/a.go", "lib/b.py", "README.md"})},
	} {
		if rapid.Bool().Draw(t, "ev") {
			f.Evidence = append(f.Evidence, e)
		}
	}
	return f
}

func genFindings(t *rapid.T) []api.Finding {
	n := rapid.IntRange(0, 40).Draw(t, "n")
	out := make([]api.Finding, n)
	for i := range out {
		out[i] = genFinding(t, i)
	}
	return out
}

func genFilters(t *rapid.T) FindingFilters {
	opt := func(name string, from []string) string {
		return rapid.SampledFrom(append([]string{""}, from...)).Draw(t, name)
	}
	return FindingFilters{
		Search:    opt("search", []string{"sql", "hash", "r1", "a2", "bellu"}),
		Severity:  opt("sev", []string{"critical", "high", "medium", "low", "info"}),
		Status:    opt("status", []string{"open", "in_progress", "resolved"}),
		Type:      opt("type", []string{"vuln", "secret"}),
		Category:  opt("cat", []string{"deps", "code"}),
		Source:    opt("src", []string{"trivy", "bellu-scan"}),
		Project:   opt("proj", []string{"a1", "a2"}),
		Purl:      opt("purl", []string{"pkg:npm/x@1", "pkg:pypi/y@2"}),
		Ecosystem: opt("eco", []string{"npm", "pypi"}),
		File:      opt("file", []string{"a.go", "src", "readme"}),
	}
}

// Feature: bellu-code-tui, Property 79: Findings filters, grouping and paging are consistent
// **Validates: Requirements 21.126, 21.127, 21.128**
func TestPropFindingsFiltersGroupingAndPaging(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		rows := genFindings(t)
		f := genFilters(t)
		shown := FilterFindings(rows, f)

		// Every shown row satisfies every filter, and no row that satisfies them is left out.
		want := 0
		for _, r := range rows {
			if f.Matches(r) {
				want++
			}
		}
		if len(shown) != want {
			t.Fatalf("%d shown, %d match", len(shown), want)
		}
		// The shown rows keep the order of the request.
		for i, k := 0, 0; i < len(rows); i++ {
			if f.Matches(rows[i]) {
				if shown[k].ID != rows[i].ID {
					t.Fatalf("shown row %d is %s, want %s", k, shown[k].ID, rows[i].ID)
				}
				k++
			}
		}
		for _, r := range shown {
			if !f.Matches(r) {
				t.Fatalf("row %s does not satisfy the filters %+v", r.ID, f)
			}
		}

		// Grouping partitions the shown rows with no row lost or repeated, and keeps the order inside a group.
		for _, by := range []GroupBy{GroupStatus, GroupSeverity, GroupNone} {
			pos := map[string]int{}
			for i, r := range shown {
				pos[r.ID] = i
			}
			seen := map[string]bool{}
			for _, g := range GroupFindings(shown, by) {
				if len(g.Rows) == 0 {
					t.Fatalf("%s: empty group %s", by, g.Key)
				}
				last := -1
				for _, r := range g.Rows {
					if seen[r.ID] {
						t.Fatalf("%s: row %s repeated", by, r.ID)
					}
					seen[r.ID] = true
					if by != GroupNone && g.Key != "other" {
						got := r.Status
						if by == GroupSeverity {
							got = strings.ToLower(r.Severity)
						}
						if got != g.Key {
							t.Fatalf("%s: row %s with %q is in group %s", by, r.ID, got, g.Key)
						}
					}
					if pos[r.ID] <= last {
						t.Fatalf("%s: order lost in group %s", by, g.Key)
					}
					last = pos[r.ID]
				}
			}
			if len(seen) != len(shown) {
				t.Fatalf("%s: %d rows grouped of %d", by, len(seen), len(shown))
			}
		}

		// Concatenating pages (with the same filters on each page, and with
		// pages that overlap) gives the rows of one request.
		var have, haveFiltered []api.Finding
		for i := 0; i < len(rows); {
			n := rapid.IntRange(1, 7).Draw(t, "page")
			j := min(i+n, len(rows))
			from := i
			if i > 0 && rapid.Bool().Draw(t, "overlap") {
				from = i - 1
			}
			have = MergePages(have, rows[from:j])
			haveFiltered = MergePages(haveFiltered, FilterFindings(rows[from:j], f))
			i = j
		}
		if len(have) != len(rows) {
			t.Fatalf("%d rows from pages, %d in one request", len(have), len(rows))
		}
		for i := range rows {
			if have[i].ID != rows[i].ID {
				t.Fatalf("row %d: %s, want %s", i, have[i].ID, rows[i].ID)
			}
		}
		if len(haveFiltered) != len(shown) {
			t.Fatalf("%d filtered rows from pages, %d in one request", len(haveFiltered), len(shown))
		}
		for i := range shown {
			if haveFiltered[i].ID != shown[i].ID {
				t.Fatalf("filtered row %d: %s, want %s", i, haveFiltered[i].ID, shown[i].ID)
			}
		}
	})
}

// A status group order the Web_App uses: in progress, open, accepted risk,
// ignored, completed, resolved (Requirement 21.128).
func TestStatusGroupsAreInWorkOrder(t *testing.T) {
	var rows []api.Finding
	for i, s := range []string{"resolved", "completed", "ignored", "accepted_risk", "open", "in_progress", "odd"} {
		rows = append(rows, api.Finding{ID: strconv.Itoa(i), Status: s})
	}
	var got []string
	for _, g := range GroupFindings(rows, GroupStatus) {
		got = append(got, g.Key)
	}
	want := []string{"in_progress", "open", "accepted_risk", "ignored", "completed", "resolved", "other"}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%v, want %v", got, want)
		}
	}
}
