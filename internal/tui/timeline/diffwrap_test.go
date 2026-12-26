package timeline

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

const longPatch = "@@ -1,2 +1,2 @@\n keep\n-" + "abcdefghijklmnopqrstuvwxyz0123456789" + "\n+" + "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789" + "\n"

var sgrRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// tokenSGR is the color parameter the profile uses for a token.
func tokenSGR(t *testing.T, p theme.Profile, tok theme.Token) string {
	t.Helper()
	c, err := p.Theme.Color(p.Mode, tok)
	if err != nil {
		t.Fatal(err)
	}
	return "38;2;" + strconv.Itoa(int(c.R)) + ";" + strconv.Itoa(int(c.G)) + ";" + strconv.Itoa(int(c.B)) + "m"
}

func stripSGR(s string) string { return sgrRE.ReplaceAllString(s, "") }

func TestRenderDiffWrapOffCutsLongLines(t *testing.T) {
	p := testProfile(t, false)
	rows := RenderDiffWrap(longPatch, 24, false, p)
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want one per diff line: %q", len(rows), rows)
	}
	if got := strings.Join(RenderDiff(longPatch, 24, p), "\n"); got != strings.Join(rows, "\n") {
		t.Fatal("wrap off must equal RenderDiff")
	}
	for _, r := range rows {
		if render.Width(r) > 24 {
			t.Fatalf("row wider than 24: %q", r)
		}
	}
	if !strings.Contains(strings.Join(rows, "\n"), render.Ellipsis) {
		t.Fatal("a cut line must end with the ellipsis")
	}
}

func TestRenderDiffWrapOnContinuesLongLinesUnified(t *testing.T) {
	p := testProfile(t, false)
	rows := RenderDiffWrap(longPatch, 24, true, p)
	if len(rows) <= 4 {
		t.Fatalf("long lines did not wrap: %q", rows)
	}
	var del, add []string
	for _, r := range rows {
		if render.Width(r) > 24 {
			t.Fatalf("row wider than 24: %q", r)
		}
		pl := stripSGR(r)
		switch {
		case strings.Contains(r, tokenSGR(t, p, "diffDelete")):
			del = append(del, pl)
		case strings.Contains(r, tokenSGR(t, p, "diffAdd")):
			add = append(add, pl)
		}
	}
	// Every character survives, and the sign appears once per diff line.
	joinBody := func(rs []string) string {
		var b strings.Builder
		for _, r := range rs {
			b.WriteString(strings.TrimRight(r[5:], " ")) // gutter of 4 cells, then the sign cell
		}
		return b.String()
	}
	if got := joinBody(del); got != "abcdefghijklmnopqrstuvwxyz0123456789" {
		t.Fatalf("deleted text = %q (%q)", got, del)
	}
	if got := joinBody(add); got != "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789" {
		t.Fatalf("added text = %q (%q)", got, add)
	}
	if len(del) < 2 || len(add) < 2 {
		t.Fatalf("continuation rows missing: %q %q", del, add)
	}
	for _, r := range del[1:] {
		if strings.Contains(r, "-") || strings.TrimSpace(r[:5]) != "" {
			t.Fatalf("continuation of a deletion repeats the sign or the numbers: %q", r)
		}
	}
	for _, r := range add[1:] {
		if strings.Contains(r, "+") || strings.TrimSpace(r[:5]) != "" {
			t.Fatalf("continuation of an addition repeats the sign or the numbers: %q", r)
		}
	}
	if strings.Count(strings.Join(del, ""), "-") != 1 || strings.Count(strings.Join(add, ""), "+") != 1 {
		t.Fatalf("sign must appear once per line: %q %q", del, add)
	}
}

func TestRenderDiffWrapOnSplitPairsWrappedRows(t *testing.T) {
	p := testProfile(t, false)
	rows := RenderDiffWrap(longPatch, 60, true, p)
	// The split layout starts at 120; force it through RenderDiffRows.
	srows, hunks := RenderDiffRows(longPatch, 60, true, true, p)
	if len(srows) <= 3 {
		t.Fatalf("split rows did not wrap: %q", srows)
	}
	_ = rows
	if len(hunks) != 1 || hunks[0] != 0 {
		t.Fatalf("hunks = %v", hunks)
	}
	for _, r := range srows {
		if render.Width(r) > 60 {
			t.Fatalf("row wider than 60: %q", r)
		}
	}
	cut, _ := RenderDiffRows(longPatch, 60, true, false, p)
	if len(cut) != 3 {
		t.Fatalf("wrap off must keep one row per pair: %q", cut)
	}
}

func TestRenderDiffRowsHunkRowsFollowWrappedLines(t *testing.T) {
	patch := "@@ -1,1 +1,1 @@\n-" + strings.Repeat("x", 50) + "\n+" + strings.Repeat("y", 50) + "\n@@ -9,1 +9,1 @@\n z\n"
	p := testProfile(t, false)
	for _, split := range []bool{false, true} {
		rows, hunks := RenderDiffRows(patch, 40, split, true, p)
		if len(hunks) != 2 {
			t.Fatalf("split=%v hunks = %v", split, hunks)
		}
		if !strings.HasPrefix(stripSGR(rows[hunks[1]]), "@@ -9,1") {
			t.Fatalf("split=%v second hunk row %d is %q", split, hunks[1], rows[hunks[1]])
		}
		_, off := RenderDiffRows(patch, 40, split, false, p)
		if off[1] >= hunks[1] {
			t.Fatalf("split=%v wrapping must move the second hunk down: off=%v on=%v", split, off, hunks)
		}
	}
}

func TestRenderDiffWrapNoColorKeepsAttributeWithoutRepeatingTheSign(t *testing.T) {
	p := testProfile(t, true)
	rows := RenderDiffWrap(longPatch, 24, true, p)
	var signs int
	for i, r := range rows {
		if strings.Contains(r, "38;") || strings.Contains(r, "48;") {
			t.Fatalf("color under NO_COLOR: %q", r)
		}
		if render.Width(r) > 24 {
			t.Fatalf("row wider than 24: %q", r)
		}
		if i > 0 { // row 0 is the hunk header
			signs += strings.Count(stripSGR(r), "+") + strings.Count(stripSGR(r), "-")
		}
	}
	if signs != 2 {
		t.Fatalf("signs = %d, want one per changed line: %q", signs, rows)
	}
	if !strings.Contains(strings.Join(rows, "\n"), "\x1b[4m") || !strings.Contains(strings.Join(rows, "\n"), "\x1b[1m") {
		t.Fatalf("continuation rows lost the bold or underline attribute: %q", rows)
	}
}
