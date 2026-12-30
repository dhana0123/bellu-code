package timeline

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// propLinkWord draws a prose word, an address or a session identifier. n makes
// every address and identifier unique inside one text.
func propLinkWord(t *rapid.T, n int) (word, target string) {
	switch rapid.IntRange(0, 2).Draw(t, "kind") {
	case 0:
		w := rapid.StringMatching(`[a-z]{1,8}`).Draw(t, "word")
		return w, ""
	case 1:
		path := rapid.StringMatching(`[a-z0-9]{1,14}(/[a-z0-9]{1,14}){0,4}`).Draw(t, "path")
		u := "https://h" + strconv.Itoa(n) + ".io/" + path
		return u, u
	default:
		id := "ses_" + rapid.StringMatching(`[a-z0-9]{3,12}`).Draw(t, "id") + strconv.Itoa(n)
		return id, id
	}
}

// Feature: bellu-code-tui, Property 83: Link detection finds valid addresses only and maps wrapped cells
// **Validates: Requirements 22.30, 22.31, 22.32**
func TestPropWrappedLinkCellsResolveToTheirSpan(t *testing.T) {
	SetSessionKnown(func(id string) bool { return strings.HasPrefix(id, "ses_") })
	t.Cleanup(func() { SetSessionKnown(nil) })
	prof := mdProfile(t)
	termtest.Check(t, func(t *rapid.T) {
		var words []string
		want := map[string]int{} // target -> number of cells it must cover
		for i, n := 0, rapid.IntRange(1, 8).Draw(t, "words"); i < n; i++ {
			w, target := propLinkWord(t, i)
			words = append(words, w)
			if target != "" {
				want[target] = utf8.RuneCountInString(target)
			}
			if target != "" { // a prose word keeps two addresses apart
				words = append(words, "and")
			}
		}
		text := strings.Join(words, " ")
		// Every detected span is one of the generated addresses.
		for _, s := range DetectLinks(text, false) {
			if _, ok := want[s.Target]; !ok || text[s.Start:s.End] != s.Target {
				t.Fatalf("span %+v in %q is not a generated address", s, text)
			}
		}
		width := rapid.IntRange(10, 60).Draw(t, "width")
		lines := RenderMarkdown(text, width, prof)
		got := map[string]int{}
		for row, l := range lines {
			for _, c := range parseCells(l) {
				lc, ok := LinkAt(lines, width, row, c.col)
				if c.ul != ok {
					t.Fatalf("width %d cell (%d,%d) underlined=%v link=%v in %q", width, row, c.col, c.ul, ok, lines)
				}
				if ok {
					got[lc.Target]++
				}
			}
		}
		for target, cells := range want {
			if got[target] != cells {
				t.Fatalf("width %d: %q covers %d cells, want %d\n%q", width, target, got[target], cells, lines)
			}
		}
		if len(got) != len(want) {
			t.Fatalf("width %d: targets %v, want %v", width, got, want)
		}
	})
}

// Feature: bellu-code-tui, Property 83: no span lies in inline code or a code block
// **Validates: Requirements 22.30, 22.31**
func TestPropNoLinkInInlineCodeOrCodeBlock(t *testing.T) {
	SetSessionKnown(func(id string) bool { return strings.HasPrefix(id, "ses_") })
	t.Cleanup(func() { SetSessionKnown(nil) })
	prof := mdProfile(t)
	termtest.Check(t, func(t *rapid.T) {
		a, _ := propLinkWord(t, 1)
		b, _ := propLinkWord(t, 2)
		width := rapid.IntRange(20, 60).Draw(t, "width")
		for name, text := range map[string]string{
			"inline": "see `" + a + "` and `" + b + "` now",
			"fenced": "```\n" + a + "\n" + b + "\n```",
			"tilde":  "~~~go\n" + a + " " + b + "\n~~~",
		} {
			lines := RenderMarkdown(text, width, prof)
			for row, l := range lines {
				for _, c := range parseCells(l) {
					if c.ul {
						t.Fatalf("%s: underlined cell (%d,%d) in %q", name, row, c.col, lines)
					}
				}
			}
			if m := LinkMap(lines, width); len(m) != 0 {
				t.Fatalf("%s: link map %+v for %q", name, m, text)
			}
		}
		if DetectLinks(a+" "+b, true) != nil {
			t.Fatal("DetectLinks found a span inside code")
		}
	})
}
