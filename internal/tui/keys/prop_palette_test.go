package keys

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// palIsSubseq reports whether q is a subsequence of s (both already lowered).
func palIsSubseq(q, s []rune) bool {
	i := 0
	for _, r := range s {
		if i < len(q) && q[i] == r {
			i++
		}
	}
	return i == len(q)
}

// palQuery draws either a random short string or a lossy subsequence of a
// registry title so both matching and non-matching queries are common.
func palQuery() *rapid.Generator[string] {
	random := rapid.StringMatching(`[a-zA-Z0-9 :/_-]{0,6}`)
	fromTitle := rapid.Custom(func(t *rapid.T) string {
		reg := Registry()
		title := reg[rapid.IntRange(0, len(reg)-1).Draw(t, "title")].Title
		var b []rune
		for _, r := range title {
			if rapid.Bool().Draw(t, "keep") {
				b = append(b, r)
			}
		}
		s := string(b)
		if rapid.Bool().Draw(t, "upper") {
			s = strings.ToUpper(s)
		}
		return s
	})
	return rapid.OneOf(random, fromTitle)
}

// Feature: bellu-code-tui, Property 36: Palette search ranks matches by score
// **Validates: Requirements 12.1**
func TestPropPaletteRanking(t *testing.T) {
	res, _ := Resolve(Defaults(), nil)
	// Actions that a group hides from the Command_Palette are not listed.
	var reg []Info
	for _, info := range Registry() {
		if !Hidden(info.Action) {
			reg = append(reg, info)
		}
	}
	order := map[Action]int{}
	for i, info := range reg {
		order[info.Action] = i
	}
	termtest.Check(t, func(rt *rapid.T) {
		query := palQuery().Draw(rt, "query")
		out := Palette(res, query)
		q := []rune(strings.ToLower(strings.TrimSpace(query)))

		listed := map[Action]bool{}
		for i, it := range out.Items {
			listed[it.Action] = true
			if !palIsSubseq(q, []rune(strings.ToLower(it.Title))) {
				rt.Fatalf("listed %q does not match %q", it.Title, query)
			}
			if i > 0 {
				p := out.Items[i-1]
				if p.Score < it.Score {
					rt.Fatalf("scores increase at %d: %d < %d", i, p.Score, it.Score)
				}
				if p.Score == it.Score && order[p.Action] > order[it.Action] {
					rt.Fatalf("tie not in registry order at %d", i)
				}
			}
		}
		for _, info := range reg {
			m := palIsSubseq(q, []rune(strings.ToLower(info.Title)))
			if m != listed[info.Action] {
				rt.Fatalf("action %q match=%v listed=%v for %q", info.Title, m, listed[info.Action], query)
			}
		}
		if len(q) == 0 && (len(out.Items) != len(reg) || out.Empty) {
			rt.Fatalf("empty query: %d items, Empty=%v", len(out.Items), out.Empty)
		}
		if out.Empty != (len(q) > 0 && len(out.Items) == 0) {
			rt.Fatalf("Empty=%v with %d items for %q", out.Empty, len(out.Items), query)
		}
	})
}
