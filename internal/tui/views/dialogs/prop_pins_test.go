package dialogs

import (
	"slices"
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 69: Pins round trip and order
// **Validates: Requirements 21.60, 21.61**
func TestPropPinnedFirstOrder(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		id := rapid.Map(rapid.IntRange(0, 11), func(i int) string { return "s" + strconv.Itoa(i) })
		ids := rapid.SliceOfNDistinct(id, 0, 8, func(s string) string { return s }).Draw(rt, "sessions")
		pinned := rapid.SliceOfNDistinct(id, 0, 8, func(s string) string { return s }).Draw(rt, "pinned")
		got := PinnedFirst(ids, pinned)
		var want []string
		for _, p := range pinned {
			if slices.Contains(ids, p) { // a pin without a session is dropped
				want = append(want, p)
			}
		}
		for _, s := range ids {
			if !slices.Contains(pinned, s) {
				want = append(want, s)
			}
		}
		if !slices.Equal(got, want) && len(got)+len(want) > 0 {
			rt.Fatalf("PinnedFirst(%v, %v) = %v, want %v", ids, pinned, got, want)
		}
	})
}
