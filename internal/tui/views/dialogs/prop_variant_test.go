package dialogs

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Feature: bellu-code-tui, Property 67: Variant cycling returns to the start and stays supported
// **Validates: Requirements 21.51, 21.52, 21.53**
func TestPropVariantCycling(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		names := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"minimal", "low", "medium", "high", "xhigh", "max", "none"}),
			0, 6, func(s string) string { return s }).Draw(rt, "levels")
		// The Core list may also hold the default spellings and repeats.
		efforts := slices.Clone(names)
		for _, noise := range rapid.SliceOfN(rapid.SampledFrom([]string{"", "default", "Default"}), 0, 2).Draw(rt, "noise") {
			efforts = slices.Insert(efforts, rapid.IntRange(0, len(efforts)).Draw(rt, "at"), noise)
		}
		if len(names) > 0 && rapid.Bool().Draw(rt, "repeat") {
			efforts = append(efforts, names[0])
		}
		levels := VariantLevels(wire.ModelEntry{Efforts: efforts})
		if !slices.Equal(levels, names) && len(levels)+len(names) > 0 {
			rt.Fatalf("VariantLevels(%v) = %v, want %v", efforts, levels, names)
		}

		cur := ""
		if len(levels) > 0 {
			cur = rapid.SampledFrom(append([]string{""}, levels...)).Draw(rt, "current")
		}
		sel := cur
		for i := 0; i < len(levels)+1; i++ {
			next := NextVariant(levels, sel)
			if len(levels) == 0 {
				if next != sel {
					rt.Fatalf("a model without levels changed %q to %q", sel, next)
				}
				continue
			}
			if next != "" && !slices.Contains(levels, next) {
				rt.Fatalf("selected %q, not default or one of %v", next, levels)
			}
			// the order is default, then each level in Core order, then default
			if sel == "" && next != levels[0] || sel != "" && next != func() string {
				if i := slices.Index(levels, sel); i+1 < len(levels) {
					return levels[i+1]
				}
				return ""
			}() {
				rt.Fatalf("after %q came %q in %v", sel, next, levels)
			}
			sel = next
		}
		if sel != cur {
			rt.Fatalf("%d presses from %q ended on %q (levels %v)", len(levels)+1, cur, sel, levels)
		}
	})
}
