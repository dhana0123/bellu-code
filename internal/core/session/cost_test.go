package session

import (
	"math"
	"testing"
)

func TestMessageCostTiers(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	p := Prices{Input: 1, Output: 2, CacheRead: 0.5, CacheWrite: 1.5,
		Tiers: []PriceTier{{OverTokens: 200000, Input: f(2), Output: f(4)}}} // partial: cache keeps base
	cases := []struct {
		name  string
		input int64
		want  float64
	}{
		{"below", 199999, (199999*1 + 1000*2) / 1e6},
		{"at threshold", 200000, (200000*1 + 1000*2) / 1e6},
		{"above", 200001, (200001*2 + 1000*4) / 1e6},
	}
	for _, c := range cases {
		if got := MessageCost(p, c.input, 1000, 0, 0); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	// Cache tokens count toward the tier input; the unset cache price keeps its base.
	got := MessageCost(p, 300000, 0, 100000, 0)
	if want := (200000*2 + 100000*0.5) / 1e6; math.Abs(got-want) > 1e-12 {
		t.Errorf("cache: got %v want %v", got, want)
	}
}
