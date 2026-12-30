package timeline

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

func TestFenwickMatchesNaive(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	h := make([]int, 50)
	for i := range h {
		h[i] = r.Intn(5)
	}
	f := NewFenwick(h)
	for k := 0; k < 200; k++ {
		i, v := r.Intn(50), r.Intn(6)
		h[i] = v
		f.Set(i, v)
		sum := 0
		for n := 0; n <= 50; n++ {
			if f.Prefix(n) != sum {
				t.Fatalf("prefix %d", n)
			}
			if n < 50 {
				sum += h[n]
			}
		}
		off := r.Intn(sum + 1)
		idx, line, ok := f.Locate(off)
		if off == sum {
			if ok {
				t.Fatal("locate past end")
			}
			continue
		}
		if !ok || line < 0 || line >= h[idx] || f.Prefix(idx)+line != off {
			t.Fatalf("locate %d -> %d,%d", off, idx, line)
		}
	}
}

func testLayout(n, h int) *Layout {
	ids := make([]string, n)
	hs := make([]int, n)
	for i := range ids {
		ids[i], hs[i] = fmt.Sprint("r", i), h
	}
	return NewLayout(ids, hs)
}

func TestScrollActionsClamped(t *testing.T) {
	l := testLayout(10, 3) // 30 lines, viewport 10, max offset 20
	st := store.ScrollState{Pinned: true}
	st = Scroll(l, st, 10, PageUp)
	if l.Offset(st, 10) != 10 || st.Pinned {
		t.Fatalf("page up: %+v", st)
	}
	st = Scroll(l, st, 10, HalfPageUp)
	if l.Offset(st, 10) != 5 {
		t.Fatalf("half up: %d", l.Offset(st, 10))
	}
	st = Scroll(l, st, 10, First)
	st = Scroll(l, st, 10, PageUp)
	if l.Offset(st, 10) != 0 {
		t.Fatal("past first")
	}
	st = Scroll(l, st, 10, HalfPageDown)
	if l.Offset(st, 10) != 5 {
		t.Fatal("half down")
	}
	st = Scroll(l, st, 10, Last)
	st = Scroll(l, st, 10, PageDown)
	if !st.Pinned || l.Offset(st, 10) != 20 {
		t.Fatalf("past last: %+v", st)
	}
	short := testLayout(1, 3)
	if o := short.Offset(Scroll(short, store.ScrollState{}, 10, PageDown), 10); o != 0 {
		t.Fatal("short content")
	}
}

func TestAnchorStaysWhenContentGrowsBelow(t *testing.T) {
	l := testLayout(10, 3)
	st := Scroll(l, store.ScrollState{Pinned: true}, 10, PageUp)
	before := l.Offset(st, 10)
	l.SetHeight("r9", 8)
	st = NoteNewContent(st)
	if !st.NewBelow || l.Offset(st, 10) != before {
		t.Fatalf("anchor moved: %+v", st)
	}
	st = Scroll(l, st, 10, Last)
	if st.NewBelow || !st.Pinned {
		t.Fatal("indicator not cleared at bottom")
	}
	if NoteNewContent(st).NewBelow {
		t.Fatal("pinned must not show indicator")
	}
}

func TestCacheLRUAndKey(t *testing.T) {
	c := NewRenderCache(2)
	calls := 0
	fn := func(r Row, w int, th string, f ExpandFlags) []string { calls++; return []string{r.ID} }
	a, b, d := Row{ID: "a", Version: 1}, Row{ID: "b", Version: 1}, Row{ID: "d", Version: 1}
	c.Render(fn, a, 80, "t", 0)
	c.Render(fn, b, 80, "t", 0)
	c.Render(fn, a, 80, "t", 0) // hit
	c.Render(fn, d, 80, "t", 0) // evicts b
	if calls != 3 || c.Len() != 2 {
		t.Fatalf("calls %d len %d", calls, c.Len())
	}
	c.Render(fn, b, 80, "t", 0)
	if calls != 4 {
		t.Fatal("b should be re-rendered")
	}
	for _, v := range []func(){
		func() { c.Render(fn, Row{ID: "b", Version: 2}, 80, "t", 0) },
		func() { c.Render(fn, b, 81, "t", 0) },
		func() { c.Render(fn, b, 80, "u", 0) },
		func() { c.Render(fn, b, 80, "t", FlagExpanded) },
	} {
		n := calls
		v()
		if calls != n+1 {
			t.Fatal("key part ignored")
		}
	}
	c.InvalidateRow("b")
	if _, ok := c.Get(CacheKey{RowID: "b", Version: 1, Width: 80, ThemeID: "t"}); ok {
		t.Fatal("invalidate failed")
	}
	if NewRenderCache(0).max != 400 {
		t.Fatal("default size")
	}
}

func TestWindowRendersOnlyOverscan(t *testing.T) {
	n := 1000
	rows := make([]Row, n)
	ids := make([]string, n)
	hs := make([]int, n)
	for i := range rows {
		ids[i], hs[i] = fmt.Sprint("r", i), 1
		rows[i] = Row{ID: ids[i], Version: 1}
	}
	l := NewLayout(ids, hs)
	rendered := map[string]bool{}
	fn := func(r Row, w int, th string, f ExpandFlags) []string { rendered[r.ID] = true; return []string{r.ID} }
	c := NewRenderCache(0)
	st := store.ScrollState{AnchorRow: "r500"}
	out := l.Window(c, fn, rows, DefaultExpand(), "t", 80, st, 10)
	if len(out) != 10 || out[0] != "r500" || out[9] != "r509" {
		t.Fatalf("out %v", out)
	}
	if len(rendered) != 30 || !rendered["r490"] || !rendered["r519"] || rendered["r489"] {
		t.Fatalf("rendered %d", len(rendered))
	}
}

func rowsOf(kind RowKind, ids ...string) []Row {
	var r []Row
	for _, id := range ids {
		r = append(r, Row{ID: id, Kind: kind})
	}
	return r
}

func TestExpandToggles(t *testing.T) {
	st := DefaultExpand()
	if st.Timestamps || st.Reasoning || st.Tools {
		t.Fatal("defaults")
	}
	rows := append(rowsOf(RowReasoning, "a", "b"), rowsOf(RowTool, "t")...)
	st = ToggleRow(st, rows[0]) // a expanded, b collapsed
	st = ToggleReasoning(st, rows)
	if !IsExpanded(st, rows[0]) || !IsExpanded(st, rows[1]) || IsExpanded(st, rows[2]) {
		t.Fatalf("expand all reasoning: %+v", st)
	}
	st = ToggleReasoning(st, rows)
	if IsExpanded(st, rows[0]) || IsExpanded(st, rows[1]) {
		t.Fatal("collapse all reasoning")
	}
	st = ToggleTools(st, rows)
	if !IsExpanded(st, rows[2]) {
		t.Fatal("tools expand")
	}
	st = ToggleTools(st, rows)
	if IsExpanded(st, rows[2]) {
		t.Fatal("tools collapse")
	}
	st2 := ToggleTimestamps(st)
	if !st2.Timestamps || st.Timestamps || FlagsFor(st2, rows[0])&FlagTimestamps == 0 {
		t.Fatal("timestamps")
	}
}
