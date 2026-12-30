package timeline

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

var dl2ANSI = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// dl2Text draws a line body: ASCII, wide CJK, or a long line.
func dl2Text(t *rapid.T, label string) string {
	switch rapid.IntRange(0, 2).Draw(t, label+"Style") {
	case 0:
		return rapid.StringMatching(`[a-z]{1,10}`).Draw(t, label)
	case 1:
		return rapid.StringMatching(`[a-z漢字日本語한글]{1,12}`).Draw(t, label)
	}
	return rapid.StringMatching(`[a-z漢字]{60,200}`).Draw(t, label)
}

// Feature: bellu-code-tui, Property 24: Diff layout depends only on width and preserves content
// Validates: Requirements 7.5, 7.6
func TestProp24DiffLayoutProperty(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		var sb strings.Builder
		sb.WriteString("--- a/f.go\n+++ b/f.go\n")
		start := 1
		var changed []string
		for h := 0; h < rapid.IntRange(1, 4).Draw(rt, "hunks"); h++ {
			sb.WriteString("@@ -" + strconv.Itoa(start) + ",9 +" + strconv.Itoa(start) + ",9 @@\n")
			n := rapid.IntRange(1, 8).Draw(rt, "n")
			for i := 0; i < n; i++ {
				k := rapid.SampledFrom([]string{"+", "-", " "}).Draw(rt, "kind")
				txt := dl2Text(rt, "text")
				sb.WriteString(k + txt + "\n")
				if k != " " {
					changed = append(changed, txt)
				}
			}
			start += 1000
		}
		patch := sb.String()
		p := testProfile(t, rapid.Bool().Draw(rt, "noColor"))

		// line numbers strictly increase per side
		lastOld, lastNew := 0, 0
		for _, l := range ParseDiff(patch) {
			if l.Old > 0 {
				if l.Old <= lastOld {
					rt.Fatalf("old numbers not increasing: %d after %d", l.Old, lastOld)
				}
				lastOld = l.Old
			}
			if l.New > 0 {
				if l.New <= lastNew {
					rt.Fatalf("new numbers not increasing: %d after %d", l.New, lastNew)
				}
				lastNew = l.New
			}
		}

		for _, w := range []int{
			rapid.IntRange(30, 119).Draw(rt, "narrow"),
			rapid.IntRange(120, 260).Draw(rt, "wide"),
			119, 120,
		} {
			lines := RenderDiff(patch, w, p)
			joined := ""
			for _, l := range lines {
				if render.Width(l) > w {
					rt.Fatalf("width %d: line is %d columns", w, render.Width(l))
				}
				joined += dl2ANSI.ReplaceAllString(l, "") + "\n"
			}
			split := strings.Contains(joined, " │ ")
			if split != IsSplitDiff(w) || IsSplitDiff(w) != (w >= 120) {
				rt.Fatalf("width %d: split=%v want %v", w, split, w >= 120)
			}
			// room for the full text: split column body or unified body, minus gutter slack
			room := w - 14
			if w >= 120 {
				room = (w-3)/2 - 14
			}
			for _, txt := range changed {
				want := txt
				if render.Width(txt) > room {
					want = string([]rune(txt)[:1]) // truncated: at least the prefix start survives
				}
				if !strings.Contains(joined, want) {
					rt.Fatalf("width %d lost %q", w, want)
				}
			}
		}
	})
}
