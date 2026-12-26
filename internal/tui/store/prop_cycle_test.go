package store_test

import (
	"fmt"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func cyAgents(n int) []wire.AgentEntry {
	out := make([]wire.AgentEntry, n)
	for i := range out {
		out[i] = wire.AgentEntry{Name: fmt.Sprintf("agent-%d", i), Mode: "primary"}
	}
	return out
}

func cyModels(n int) []wire.ModelRef {
	out := make([]wire.ModelRef, n)
	for i := range out {
		out[i] = wire.ModelRef{ProviderID: fmt.Sprintf("p%d", i%2), ModelID: fmt.Sprintf("m%d", i)}
	}
	return out
}

// Feature: bellu-code-tui, Property 20: Agent and recent-model cycling wrap and are stable at one
// **Validates: Requirements 6.1, 6.2, 6.7, 6.8**
func TestPropCycleAgent(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(0, 12).Draw(rt, "n")
		agents := cyAgents(n)
		start := "agent-0"
		if n > 0 {
			start = agents[rapid.IntRange(0, n-1).Draw(rt, "startIdx")].Name
		}
		if n < 2 {
			for _, dir := range []int{1, -1} {
				if got := store.CycleAgent(agents, start, dir); got != start {
					rt.Fatalf("n=%d dir=%d: got %q, want unchanged %q", n, dir, got, start)
				}
			}
			return
		}
		cur := start
		for i := 0; i < n; i++ {
			cur = store.CycleAgent(agents, cur, 1)
		}
		if cur != start {
			rt.Fatalf("n=%d forward steps: got %q, want %q", n, cur, start)
		}
		cur = start
		for i := 0; i < n; i++ {
			cur = store.CycleAgent(agents, cur, -1)
		}
		if cur != start {
			rt.Fatalf("n=%d back steps: got %q, want %q", n, cur, start)
		}
		// Random walk: forward then back is identity at every step.
		dirs := rapid.SliceOfN(rapid.SampledFrom([]int{1, -1}), 0, 30).Draw(rt, "dirs")
		cur = start
		for _, d := range dirs {
			next := store.CycleAgent(agents, cur, d)
			if back := store.CycleAgent(agents, next, -d); back != cur {
				rt.Fatalf("dir=%d from %q: next %q, inverse %q", d, cur, next, back)
			}
			cur = next
		}
	})
}

// Feature: bellu-code-tui, Property 20: Agent and recent-model cycling wrap and are stable at one
// **Validates: Requirements 6.1, 6.2, 6.7, 6.8**
func TestPropCycleRecentModel(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		m := rapid.IntRange(0, 5).Draw(rt, "m")
		recent := cyModels(m)
		start := wire.ModelRef{ProviderID: "p0", ModelID: "m0"}
		if m > 0 {
			start = recent[rapid.IntRange(0, m-1).Draw(rt, "startIdx")]
		}
		if m < 2 {
			got, ok := store.CycleRecentModel(recent, start)
			if ok || got != start {
				rt.Fatalf("m=%d: got (%v,%v), want (%v,false)", m, got, ok, start)
			}
			got, ok = store.CycleRecentModelDir(recent, start, -1)
			if ok || got != start {
				rt.Fatalf("m=%d back: got (%v,%v), want (%v,false)", m, got, ok, start)
			}
			return
		}
		cur := start
		for i := 0; i < m; i++ {
			var ok bool
			cur, ok = store.CycleRecentModel(recent, cur)
			if !ok {
				rt.Fatalf("m=%d: ok=false with >=2 models", m)
			}
		}
		if cur != start {
			rt.Fatalf("m=%d forward steps: got %v, want %v", m, cur, start)
		}
		dirs := rapid.SliceOfN(rapid.SampledFrom([]int{1, -1}), 0, 30).Draw(rt, "dirs")
		cur = start
		for _, d := range dirs {
			next, ok := store.CycleRecentModelDir(recent, cur, d)
			if !ok {
				rt.Fatalf("m=%d: ok=false with >=2 models", m)
			}
			back, _ := store.CycleRecentModelDir(recent, next, -d)
			if back != cur {
				rt.Fatalf("dir=%d from %v: next %v, inverse %v", d, cur, next, back)
			}
			cur = next
		}
	})
}
