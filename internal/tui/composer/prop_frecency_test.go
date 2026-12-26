package composer

import (
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 82: Frecency ranking keeps the Core paths and orders by score
// **Validates: Requirements 22.73, 22.74**
func TestFrecencyRankKeepsPathsAndOrdersByScore(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		paths := rapid.SliceOfN(rapid.StringMatching(`[a-d]{1,3}`), 0, 30).Draw(t, "paths")
		scores := map[string]float64{}
		for _, p := range paths {
			if rapid.Bool().Draw(t, "used") {
				scores[p] = rapid.Float64Range(0, 50).Draw(t, "score")
			}
		}
		// Position of the first occurrence; duplicates keep their own slot.
		got := RankByFrecency(paths, func(p string) float64 { return scores[p] })
		a, b := append([]string(nil), paths...), append([]string(nil), got...)
		sort.Strings(a)
		sort.Strings(b)
		if len(a) != len(b) {
			t.Fatalf("length changed: %v -> %v", paths, got)
		}
		for i := range a {
			if a[i] != b[i] {
				t.Fatalf("paths changed: %v -> %v", paths, got)
			}
		}
		// No entry: the order of the unused paths is the Core order.
		var coreUnused, gotUnused []string
		for _, p := range paths {
			if _, ok := scores[p]; !ok {
				coreUnused = append(coreUnused, p)
			}
		}
		for _, p := range got {
			if _, ok := scores[p]; !ok {
				gotUnused = append(gotUnused, p)
			}
		}
		for i := range coreUnused {
			if coreUnused[i] != gotUnused[i] {
				t.Fatalf("unused order changed: %v -> %v", coreUnused, gotUnused)
			}
		}
		// Unique paths: the product never increases down the result.
		if len(uniq(paths)) == len(paths) {
			pos := map[string]int{}
			for i, p := range paths {
				pos[p] = i
			}
			prod := func(p string) float64 { return (1 + scores[p]) / float64(pos[p]+1) }
			for i := 1; i < len(got); i++ {
				if prod(got[i-1]) < prod(got[i]) {
					t.Fatalf("not ordered by product at %d: %v", i, got)
				}
			}
		}
	})
}

func uniq(s []string) map[string]bool {
	m := map[string]bool{}
	for _, p := range s {
		m[p] = true
	}
	return m
}

// Feature: bellu-code-tui, Property 82 (score): the score falls with age and rises with the count
// **Validates: Requirements 22.73, 22.74**
func TestFrecencyScoreMonotone(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		f := float64(rapid.IntRange(1, 500).Draw(t, "freq"))
		now := int64(rapid.IntRange(1_000_000, 2_000_000_000).Draw(t, "now"))
		a := int64(rapid.IntRange(0, 900_000_000).Draw(t, "age1"))
		b := a + int64(rapid.IntRange(1, 900_000_000).Draw(t, "extra"))
		if FrecencyScore(f, now-a, now) < FrecencyScore(f, now-b, now) {
			t.Fatalf("older use scored higher: age %d vs %d", a, b)
		}
		if FrecencyScore(f+1, now-a, now) < FrecencyScore(f, now-a, now) {
			t.Fatalf("higher count scored lower")
		}
	})
}

func TestFrecencyScoreMatchesReferenceFormula(t *testing.T) {
	const day = 86400000
	if got := FrecencyScore(4, 0, day); got != 2 {
		t.Fatalf("4 uses one day ago = %v, want 2", got)
	}
	if got := FrecencyScore(3, 10, 10); got != 3 {
		t.Fatalf("now = %v, want 3", got)
	}
	if FrecencyScore(0, 0, 5) != 0 {
		t.Fatal("no use must score 0")
	}
}

func TestRankPrefersUsedPathAtEqualFooting(t *testing.T) {
	got := RankByFrecency([]string{"a", "b", "c"}, func(p string) float64 {
		if p == "b" {
			return 3 // (1+3)/2 = 2 beats a's 1
		}
		return 0
	})
	if got[0] != "b" || got[1] != "a" || got[2] != "c" {
		t.Fatalf("got %v", got)
	}
}
