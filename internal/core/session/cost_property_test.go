package session

import (
	"sort"
	"testing"

	"pgregory.net/rapid"
)

// Feature: opencode-parity-gaps, Property 2: Tier selection
//
// **Validates: Requirements 2.2, 2.3, 2.4**

func optPrice(t *rapid.T, name string) *float64 {
	if !rapid.Bool().Draw(t, name+"Set") {
		return nil
	}
	v := float64(rapid.IntRange(0, 10_000).Draw(t, name)) / 100
	return &v
}

func TestProperty2_TierSelection(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		price := func(n string) float64 { return float64(rapid.IntRange(0, 10_000).Draw(t, n)) / 100 }
		base := Prices{Input: price("in"), Output: price("out"), CacheRead: price("cr"), CacheWrite: price("cw")}
		thresholds := rapid.SliceOfN(rapid.Int64Range(0, 1000), 0, 5).Draw(t, "thresholds")
		sort.Slice(thresholds, func(i, j int) bool { return thresholds[i] < thresholds[j] })
		for _, th := range thresholds {
			base.Tiers = append(base.Tiers, PriceTier{
				OverTokens: th, Input: optPrice(t, "ti"), Output: optPrice(t, "to"),
				CacheRead: optPrice(t, "tcr"), CacheWrite: optPrice(t, "tcw"),
			})
		}
		input := rapid.Int64Range(0, 1100).Draw(t, "input")

		// Oracle: per field, the value of the highest exceeded tier that sets
		// it, else the base price.
		var di, do, dcr, dcw bool
		want := Prices{Input: base.Input, Output: base.Output, CacheRead: base.CacheRead, CacheWrite: base.CacheWrite}
		for i := len(base.Tiers) - 1; i >= 0; i-- {
			tr := base.Tiers[i]
			if input <= tr.OverTokens {
				continue
			}
			if !di && tr.Input != nil {
				want.Input, di = *tr.Input, true
			}
			if !do && tr.Output != nil {
				want.Output, do = *tr.Output, true
			}
			if !dcr && tr.CacheRead != nil {
				want.CacheRead, dcr = *tr.CacheRead, true
			}
			if !dcw && tr.CacheWrite != nil {
				want.CacheWrite, dcw = *tr.CacheWrite, true
			}
		}

		got := base.tiered(input)
		if got.Input != want.Input || got.Output != want.Output || got.CacheRead != want.CacheRead || got.CacheWrite != want.CacheWrite {
			t.Fatalf("input=%d got %+v want %+v", input, got, want)
		}
	})
}
