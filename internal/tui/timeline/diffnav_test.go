package timeline

import (
	"strconv"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"pgregory.net/rapid"
)

const navPatch = "--- a/f.go\n+++ b/f.go\n@@ -1,3 +1,3 @@\n a\n-b\n-c\n+B\n d\n@@ -10,2 +10,3 @@\n x\n+y\n+z\n"

func TestHunksUnified(t *testing.T) {
	got := Hunks(navPatch)
	// rows: @@, a, -b, -c, +B, d, @@, x, +y, +z
	if len(got) != 2 || got[0] != 0 || got[1] != 6 {
		t.Fatalf("Hunks = %v, want [0 6]", got)
	}
	if h := Hunks(""); len(h) != 0 {
		t.Fatalf("empty patch has hunks %v", h)
	}
}

func TestHunkRowsSplitPairsChanges(t *testing.T) {
	// split rows: @@, a, (-b|+B), (-c|), d, @@, x, (|+y), (|+z)
	got := HunkRows(navPatch, true)
	if len(got) != 2 || got[0] != 0 || got[1] != 5 {
		t.Fatalf("HunkRows split = %v, want [0 5]", got)
	}
}

func TestNextHunk(t *testing.T) {
	h := []int{0, 6, 12}
	for _, c := range []struct{ pos, dir, want int }{
		{0, 1, 6}, {6, 1, 12}, {12, 1, 12}, {3, 1, 6}, {3, -1, 0}, {0, -1, 0}, {7, -1, 6}, {20, -1, 12}, {5, 0, 5},
	} {
		if got := NextHunk(c.pos, h, c.dir); got != c.want {
			t.Errorf("NextHunk(%d, dir %d) = %d, want %d", c.pos, c.dir, got, c.want)
		}
	}
	if got := NextHunk(4, nil, 1); got != 4 {
		t.Errorf("no hunks: %d", got)
	}
}

func TestNextFile(t *testing.T) {
	for _, c := range []struct{ pos, n, dir, want int }{
		{0, 3, 1, 1}, {2, 3, 1, 2}, {1, 3, -1, 0}, {0, 3, -1, 0}, {0, 0, 1, 0},
	} {
		if got := NextFile(c.pos, c.n, c.dir); got != c.want {
			t.Errorf("NextFile(%d,%d,%d) = %d, want %d", c.pos, c.n, c.dir, got, c.want)
		}
	}
}

// Feature: bellu-code-tui, Property 64: Diff hunk and file navigation lands on starts
// **Validates: Requirements 21.33, 21.34**
func TestProp64DiffNavigationLandsOnStarts(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		var sb strings.Builder
		sb.WriteString("--- a/f\n+++ b/f\n")
		for h := 0; h < rapid.IntRange(1, 6).Draw(rt, "hunks"); h++ {
			sb.WriteString("@@ -" + strconv.Itoa(h*20+1) + ",5 +" + strconv.Itoa(h*20+1) + ",5 @@\n")
			for i := 0; i < rapid.IntRange(1, 8).Draw(rt, "n"); i++ {
				sb.WriteString(rapid.SampledFrom([]string{"+x\n", "-x\n", " x\n"}).Draw(rt, "line"))
			}
		}
		patch := sb.String()
		split := rapid.Bool().Draw(rt, "split")
		hunks := HunkRows(patch, split)
		rows := RenderDiffMode(patch, 100, split, theme.Profile{NoColor: true})
		for _, h := range hunks {
			if h >= len(rows) || !strings.HasPrefix(strings.TrimSpace(rows[h]), "@@") {
				rt.Fatalf("hunk row %d is %q", h, rows[min(h, len(rows)-1)])
			}
		}
		pos := rapid.IntRange(-2, len(rows)+2).Draw(rt, "pos")
		next, prev := NextHunk(pos, hunks, 1), NextHunk(pos, hunks, -1)
		wantNext, wantPrev := pos, pos
		for _, h := range hunks {
			if h > pos {
				wantNext = h
				break
			}
		}
		for i := len(hunks) - 1; i >= 0; i-- {
			if hunks[i] < pos {
				wantPrev = hunks[i]
				break
			}
		}
		if next != wantNext || prev != wantPrev {
			rt.Fatalf("pos %d: next %d (want %d), prev %d (want %d), hunks %v", pos, next, wantNext, prev, wantPrev, hunks)
		}
		n := rapid.IntRange(0, 8).Draw(rt, "files")
		p := rapid.IntRange(0, max(n-1, 0)).Draw(rt, "filepos")
		if f := NextFile(p, n, 1); n > 0 && ((p+1 < n && f != p+1) || (p+1 >= n && f != p)) {
			rt.Fatalf("NextFile(%d,%d,1) = %d", p, n, f)
		}
		if f := NextFile(p, n, -1); (p > 0 && f != p-1) || (p == 0 && f != p) {
			rt.Fatalf("NextFile(%d,%d,-1) = %d", p, n, f)
		}
	})
}

func TestReviewMarksToggleAndInvalidate(t *testing.T) {
	m := NewReviewMarks()
	k := ReviewKey{"s1", "session", "a.go"}
	if m.Marked(k, "d1") {
		t.Fatal("marked before toggle")
	}
	if !m.Toggle(k, "d1") || !m.Marked(k, "d1") {
		t.Fatal("toggle should mark")
	}
	if m.Marked(ReviewKey{"s1", "last", "a.go"}, "d1") || m.Marked(ReviewKey{"s2", "session", "a.go"}, "d1") {
		t.Fatal("marks are per session and source")
	}
	if m.Marked(k, "d2") {
		t.Fatal("a changed diff must drop the mark")
	}
	if m.Marked(k, "d1") {
		t.Fatal("the mark must stay dropped when the old text returns")
	}
	m.Toggle(k, "d1")
	if m.Toggle(k, "d1") {
		t.Fatal("second toggle should unmark")
	}
}

// Feature: bellu-code-tui, Property 65: Review marks toggle and invalidate
// **Validates: Requirements 21.38, 21.39**
func TestProp65ReviewMarksToggleAndInvalidate(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 8).Draw(rt, "files")
		files := make([]ReviewFile, n)
		for i := range files {
			files[i] = ReviewFile{Path: "f" + strconv.Itoa(i), Text: rapid.StringMatching(`[a-z]{0,6}`).Draw(rt, "text")}
		}
		m := NewReviewMarks()
		want := map[int]bool{}
		for _, i := range rapid.SliceOfN(rapid.IntRange(0, n-1), 0, 30).Draw(rt, "toggles") {
			m.Toggle(ReviewKey{"s", "session", files[i].Path}, files[i].Text)
			want[i] = !want[i]
		}
		cnt := 0
		for _, v := range want {
			if v {
				cnt++
			}
		}
		if got := m.Count("s", "session", files); got != cnt {
			rt.Fatalf("count %d, want %d", got, cnt)
		}
		// toggling a file twice restores its mark
		twice := rapid.IntRange(0, n-1).Draw(rt, "twice")
		tk := ReviewKey{"s", "session", files[twice].Path}
		before := m.Marked(tk, files[twice].Text)
		m.Toggle(tk, files[twice].Text)
		m.Toggle(tk, files[twice].Text)
		if m.Marked(tk, files[twice].Text) != before {
			rt.Fatalf("double toggle changed the mark of %s", files[twice].Path)
		}
		// a file whose diff text changed has no mark
		changed := rapid.IntRange(0, n-1).Draw(rt, "changed")
		files[changed].Text += "!"
		wantAfter := cnt
		if want[changed] {
			wantAfter--
		}
		if got := m.Count("s", "session", files); got != wantAfter {
			rt.Fatalf("after change: count %d, want %d", got, wantAfter)
		}
	})
}
