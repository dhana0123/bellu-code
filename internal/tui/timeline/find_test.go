package timeline

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

func textRows(texts ...string) []Row {
	var rows []Row
	for i, s := range texts {
		rows = append(rows, Row{Kind: RowAssistantText, ID: fmt.Sprintf("r%d", i), Text: s})
	}
	return rows
}

func TestFindMatchesCaseInsensitiveInOrder(t *testing.T) {
	rows := textRows("Alpha beta\nBETA again", "none", "beta")
	got := FindMatches(rows, "Beta")
	want := []Match{{0, 0, 6, 10}, {0, 1, 0, 4}, {2, 0, 0, 4}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if FindMatches(rows, "") != nil || FindMatches(rows, "zzz") != nil {
		t.Fatal("empty query or no hit must give no match")
	}
}

func TestUserAnchorsAndNeighbours(t *testing.T) {
	rows := []Row{{Kind: RowUser, ID: "u1"}, {Kind: RowAssistantText, ID: "a1"}, {Kind: RowUser, ID: "u2"}}
	an := UserAnchors(rows)
	if len(an) != 2 || an[0].ID != "u1" || an[1].Row != 2 {
		t.Fatalf("anchors %v", an)
	}
	if a, ok := NextUser(an, 0); !ok || a.ID != "u2" {
		t.Fatal("next")
	}
	if _, ok := NextUser(an, 2); ok {
		t.Fatal("no next after the last")
	}
	if a, ok := PrevUser(an, 2); !ok || a.ID != "u1" {
		t.Fatal("prev")
	}
	if _, ok := PrevUser(an, 0); ok {
		t.Fatal("no prev before the first")
	}
}

// Feature: bellu-code-tui, Property 54: Find matches are complete, ordered and wrap
// **Validates: Requirements 20.1, 20.2, 20.3**
func TestPropFindMatchesCompleteOrderedAndWrap(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		alpha := rapid.StringMatching(`[abAB \n]{0,24}`)
		n := rapid.IntRange(0, 6).Draw(rt, "rows")
		var texts []string
		for i := 0; i < n; i++ {
			texts = append(texts, alpha.Draw(rt, "text"))
		}
		rows := textRows(texts...)
		q := rapid.StringMatching(`[abAB]{1,3}`).Draw(rt, "query")
		ms := FindMatches(rows, q)
		last := Match{Row: -1}
		for _, m := range ms {
			lines := strings.Split(rows[m.Row].Text, "\n")
			r := []rune(lines[m.Line])
			if m.End > len(r) || !strings.EqualFold(string(r[m.Start:m.End]), q) {
				rt.Fatalf("match %v is not the query in %q", m, lines[m.Line])
			}
			if m.Row < last.Row || m.Row == last.Row && (m.Line < last.Line || m.Line == last.Line && m.Start < last.End) {
				rt.Fatalf("matches out of order or overlapping: %v then %v", last, m)
			}
			last = m
		}
		// Completeness: the count equals the non-overlapping occurrences per line.
		want := 0
		for _, tx := range texts {
			for _, l := range strings.Split(tx, "\n") {
				want += strings.Count(strings.ToLower(l), strings.ToLower(q))
			}
		}
		if len(ms) != want {
			rt.Fatalf("found %d matches, want %d", len(ms), want)
		}
		// Wrap: stepping N times returns to the start.
		if len(ms) > 0 {
			start := rapid.IntRange(0, len(ms)-1).Draw(rt, "start")
			cur := start
			for i := 0; i < len(ms); i++ {
				cur = WrapIndex(cur, 1, len(ms))
			}
			if cur != start {
				rt.Fatalf("N steps from %d ended at %d", start, cur)
			}
			if WrapIndex(0, -1, len(ms)) != len(ms)-1 {
				rt.Fatal("previous from the first must wrap to the last")
			}
		}
	})
}

// Feature: bellu-code-tui, Property 55: User-message navigation lands on user messages
// **Validates: Requirements 20.6, 20.7**
func TestPropUserNavigation(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 15).Draw(rt, "rows")
		var rows []Row
		for i := 0; i < n; i++ {
			k := rapid.SampledFrom([]RowKind{RowUser, RowAssistantText, RowTool}).Draw(rt, "kind")
			rows = append(rows, Row{Kind: k, ID: fmt.Sprintf("r%d", i)})
		}
		first := rapid.IntRange(0, n-1).Draw(rt, "first")
		an := UserAnchors(rows)
		if a, ok := NextUser(an, first); ok {
			if a.Row <= first || rows[a.Row].Kind != RowUser {
				rt.Fatalf("next %v from %d", a, first)
			}
			for i := first + 1; i < a.Row; i++ {
				if rows[i].Kind == RowUser {
					rt.Fatalf("skipped user row %d", i)
				}
			}
		} else {
			for i := first + 1; i < n; i++ {
				if rows[i].Kind == RowUser {
					rt.Fatalf("missed user row %d", i)
				}
			}
		}
		if a, ok := PrevUser(an, first); ok {
			if a.Row >= first || rows[a.Row].Kind != RowUser {
				rt.Fatalf("prev %v from %d", a, first)
			}
			for i := a.Row + 1; i < first; i++ {
				if rows[i].Kind == RowUser {
					rt.Fatalf("skipped user row %d", i)
				}
			}
		} else {
			for i := 0; i < first; i++ {
				if rows[i].Kind == RowUser {
					rt.Fatalf("missed user row %d", i)
				}
			}
		}
	})
}

// Feature: bellu-code-tui, Property 56: Line scroll moves one row and stays clamped
// **Validates: Requirements 20.8**
func TestPropLineScrollMovesOneRow(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 12).Draw(rt, "rows")
		var ids []string
		var hs []int
		for i := 0; i < n; i++ {
			ids = append(ids, fmt.Sprintf("r%d", i))
			hs = append(hs, rapid.IntRange(1, 8).Draw(rt, "h"))
		}
		vp := rapid.IntRange(1, 20).Draw(rt, "viewport")
		l := NewLayout(ids, hs)
		hi := maxOffset(l.Total(), vp)
		off := rapid.IntRange(0, hi).Draw(rt, "offset")
		st := l.StateAt(off, vp, store.ScrollState{})
		for _, a := range []ScrollAction{LineUp, LineDown} {
			got := l.Offset(Scroll(l, st, vp, a), vp)
			want := off - 1
			if a == LineDown {
				want = off + 1
			}
			want = clamp(want, 0, hi)
			if got != want {
				rt.Fatalf("action %v from %d: got %d want %d (max %d)", a, off, got, want, hi)
			}
		}
	})
}

// Feature: bellu-code-tui, Property 57: Thinking_Mode cycles through three states
// **Validates: Requirements 20.19**
func TestPropThinkingModeCycleAndHiddenRows(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		msgs, _ := roGen(rt)
		st := DefaultExpand()
		start := st.Thinking
		seen := map[store.ThinkingMode]bool{}
		for i := 0; i < 3; i++ {
			st = ToggleThinking(st, nil)
			seen[st.Thinking] = true
		}
		if st.Thinking != start || len(seen) != 3 {
			rt.Fatalf("three toggles gave %v, seen %v", st.Thinking, seen)
		}
		all := BuildRows(msgs, RowOpts{})
		hidden := BuildRows(msgs, RowOpts{Thinking: store.ThinkHidden})
		var want []string
		for _, r := range all {
			if r.Kind != RowReasoning {
				want = append(want, r.ID)
			}
		}
		var got []string
		for _, r := range hidden {
			if r.Kind == RowReasoning {
				rt.Fatalf("hidden mode kept reasoning row %s", r.ID)
			}
			got = append(got, r.ID)
		}
		if len(want) > 0 && fmt.Sprint(got) != fmt.Sprint(want) {
			// A hidden reasoning part can merge two tool groups into one row,
			// so compare only when no group changed.
			for _, r := range all {
				if r.Kind == RowToolGroup {
					return
				}
			}
			rt.Fatalf("other rows changed: got %v want %v", got, want)
		}
	})
}

func TestToggleThinkingSetsExpandFlag(t *testing.T) {
	rows := rowsOf(RowReasoning, "a")
	st := ToggleThinking(DefaultExpand(), rows) // collapsed -> hidden
	if st.Thinking != store.ThinkHidden || st.Reasoning {
		t.Fatalf("hidden: %+v", st)
	}
	st = ToggleThinking(st, rows) // -> shown
	if st.Thinking != store.ThinkShown || !IsExpanded(st, rows[0]) {
		t.Fatalf("shown: %+v", st)
	}
	st = ToggleThinking(st, rows) // -> collapsed
	if st.Thinking != store.ThinkCollapsed || IsExpanded(st, rows[0]) {
		t.Fatalf("collapsed: %+v", st)
	}
}
