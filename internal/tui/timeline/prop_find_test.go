package timeline

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 54: Find matches are complete, ordered and wrap
// **Validates: Requirements 20.1, 20.2, 20.3**
//
// Complements TestPropFindMatchesCompleteOrderedAndWrap: it compares the exact
// match positions with a naive scan (overlap-prone alphabet), includes
// activity rows whose text comes from children, and checks that next wraps
// from the last match to the first.
func TestPropFindExactPositionsChildrenAndForwardWrap(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		text := rapid.StringMatching(`[aA\n]{0,16}`)
		n := rapid.IntRange(0, 5).Draw(rt, "rows")
		var rows []Row
		for i := 0; i < n; i++ {
			r := Row{Kind: RowAssistantText, ID: "r", Text: text.Draw(rt, "text")}
			if rapid.Bool().Draw(rt, "activity") {
				r = Row{Kind: RowAssistantText, ID: "g", Children: []Row{
					{Kind: RowAssistantText, Text: text.Draw(rt, "c1")},
					{Kind: RowAssistantText, Text: text.Draw(rt, "c2")},
				}}
			}
			rows = append(rows, r)
		}
		q := rapid.StringMatching(`[aA]{1,3}`).Draw(rt, "query")
		got := FindMatches(rows, q)

		var want []Match
		for i, r := range rows {
			for li, line := range strings.Split(RowText(r), "\n") {
				l := []rune(strings.ToLower(line))
				lq := []rune(strings.ToLower(q))
				for p := 0; p+len(lq) <= len(l); {
					if string(l[p:p+len(lq)]) == string(lq) {
						want = append(want, Match{i, li, p, p + len(lq)})
						p += len(lq)
					} else {
						p++
					}
				}
			}
		}
		if len(got) != len(want) {
			rt.Fatalf("got %v want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				rt.Fatalf("match %d: got %v want %v", i, got[i], want[i])
			}
		}
		if len(got) > 0 {
			if WrapIndex(len(got)-1, 1, len(got)) != 0 {
				rt.Fatal("next from the last match must wrap to the first")
			}
		} else if WrapIndex(0, 1, 0) != 0 {
			rt.Fatal("no matches: index stays 0")
		}
	})
}
