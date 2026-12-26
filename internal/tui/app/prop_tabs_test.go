package app_test

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func tbID(i int) string { return string(rune('A' + i)) }

// Feature: bellu-code-tui, Property 58: Tab slot mapping and closing
// **Validates: Requirements 20.36, 20.37, 20.39, 20.40**
func TestTabsPropertySlotsCloseReopen(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 20).Draw(rt, "n")
		tb := app.NewTabs()
		for i := 0; i < n; i++ {
			tb.Open(tbID(i))
		}
		// Re-opening existing ids never duplicates tabs.
		for _, i := range rapid.SliceOfN(rapid.IntRange(0, n-1), 0, 10).Draw(rt, "reopens") {
			tb.Open(tbID(i))
		}
		if len(tb.Items) != n {
			rt.Fatalf("duplicate tabs: %v", tb.Items)
		}

		// Slot N activates the Nth tab, or leaves the active tab unchanged.
		d := rapid.IntRange(1, 9).Draw(rt, "digit")
		before := tb.Active
		ok := tb.Activate(d)
		if ok != (d <= n) {
			rt.Fatalf("activate(%d) with %d tabs = %v", d, n, ok)
		}
		if ok && tb.ActiveID() != tbID(d-1) {
			rt.Fatalf("slot %d active %q", d, tb.ActiveID())
		}
		if !ok && tb.Active != before {
			rt.Fatal("absent slot moved the active tab")
		}

		// Close picks the right neighbour, else the left one, else none.
		var stack []string
		closes := 0
		for len(tb.Items) > 0 && rapid.Bool().Draw(rt, "close") {
			i := tb.Active
			items := slices.Clone(tb.Items)
			want := ""
			switch {
			case i+1 < len(items):
				want = items[i+1]
			case i > 0:
				want = items[i-1]
			}
			closed, _ := tb.Close()
			if closed != items[i] {
				rt.Fatalf("closed %q want %q", closed, items[i])
			}
			stack = append(stack, closed)
			closes++
			if len(stack) > app.MaxClosedTabs {
				stack = stack[1:]
			}
			if tb.ActiveID() != want {
				rt.Fatalf("after close active %q want %q (items %v)", tb.ActiveID(), want, tb.Items)
			}
			if len(tb.Items) > 0 && (tb.Active < 0 || tb.Active >= len(tb.Items)) {
				rt.Fatalf("active %d out of range", tb.Active)
			}
		}
		if len(tb.Closed) > app.MaxClosedTabs {
			rt.Fatalf("closed stack %d exceeds %d", len(tb.Closed), app.MaxClosedTabs)
		}

		// Reopen restores the most recently closed tab, once per stack entry.
		for len(stack) > 0 {
			want := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			got, ok := tb.Reopen()
			if !ok || got != want || tb.ActiveID() != want {
				rt.Fatalf("reopen = %q %v, want %q", got, ok, want)
			}
		}
		// Tabs pushed off the bounded closed stack cannot come back.
		lost := max(0, closes-app.MaxClosedTabs)
		if len(tb.Items) != n-lost {
			rt.Fatalf("tabs after reopening all = %v (want %d)", tb.Items, n-lost)
		}
		if _, ok := tb.Reopen(); ok {
			rt.Fatal("reopen with an empty stack must report false")
		}
	})
}
