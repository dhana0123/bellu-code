package panels

// Unit tests of the Diff_Viewer colors (Requirements 21.31 and 21.38, task
// 22.32): the added and deleted counts of the file tree in `diffAdd` and
// `diffDelete`, a reviewed file with its check mark in `success` and its name
// in `text-weak`, and the reviewed count of the header in `success`. The text
// of these rows is covered by diffviewer_test.go; these tests read the colors.

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
)

func dvOpenBellu(t *testing.T) (*DiffViewer, func(int, int) []string, func(string) string) {
	t.Helper()
	prof, sgr := belluProfile(t)
	v := NewDiffViewer(DiffOptions{Profile: prof, Marks: timeline.NewReviewMarks()})
	env := dvEnv()
	v.Render(env, 100, 24)
	v.Enter(env, "s1")
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceSession, Req: v.req, Files: dvFiles()})
	render := func(w, h int) []string { return v.Render(env, w, h) }
	return v, render, func(tok string) string { return sgr(theme.Token(tok)) }
}

// treeRow returns the rendered tree row of a file name.
func treeRow(t *testing.T, rows []string, name string) string {
	t.Helper()
	for _, r := range rows {
		if strings.Contains(r, name) && strings.Contains(r, "│") {
			return r
		}
	}
	t.Fatalf("no tree row for %s in\n%s", name, dvText(rows))
	return ""
}

func TestDiffTreeCountsUseTheDiffTokens(t *testing.T) {
	_, render, sgr := dvOpenBellu(t)
	row := treeRow(t, render(100, 24), "c.go")
	if !strings.Contains(row, sgr("diffAdd")+"+9") {
		t.Errorf("added count not in diffAdd: %q", row)
	}
	if !strings.Contains(row, sgr("diffDelete")+"-0") {
		t.Errorf("deleted count not in diffDelete: %q", row)
	}
}

func TestReviewMarkColorsAndHeaderCount(t *testing.T) {
	v, render, sgr := dvOpenBellu(t)
	before := treeRow(t, render(100, 24), "b.go")
	if strings.Contains(before, "✓") {
		t.Fatalf("unreviewed file has a mark: %q", before)
	}
	v.Key(dvEnv(), ck("m"))
	rows := render(100, 24)
	row := treeRow(t, rows, "b.go")
	if !strings.Contains(row, sgr("success")+"✓") {
		t.Errorf("check mark not in success: %q", row)
	}
	if !strings.Contains(row, sgr("text-weak")+"b.go") {
		t.Errorf("reviewed name not in text-weak: %q", row)
	}
	if !strings.Contains(rows[0], sgr("success")+"1/4") {
		t.Errorf("header count not in success: %q", rows[0])
	}
	// Another file keeps its normal name color.
	if other := treeRow(t, rows, "c.go"); strings.Contains(other, sgr("text-weak")+"c.go") || strings.Contains(other, "✓") {
		t.Errorf("unreviewed file drawn as reviewed: %q", other)
	}
}
