package statefiles

import (
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 82: the stored Frecency list never holds more than 1000 entries
// **Validates: Requirements 22.73**
func TestPropFrecencyListNeverExceedsTheCap(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		// A stored list at, below or above the cap, with distinct paths.
		n := rapid.SampledFrom([]int{0, 1, 10, MaxFrecencyEntries - 1, MaxFrecencyEntries, MaxFrecencyEntries + 1, MaxFrecencyEntries + 200}).Draw(t, "stored")
		list := make([]FrecencyEntry, n)
		for i := range list {
			list[i] = FrecencyEntry{
				Path: "/p/" + strconv.Itoa(i), Frequency: float64(rapid.IntRange(1, 50).Draw(t, "freq")),
				LastOpen: int64(rapid.IntRange(0, 1_000_000).Draw(t, "last")),
			}
		}

		// Loading a stored list keeps at most the cap, the most recent ones.
		s := NewMemory()
		if err := s.Named("frecency").Save(list); err != nil {
			t.Fatal(err)
		}
		f := s.Frecency()
		loaded := f.Entries()
		if len(loaded) > MaxFrecencyEntries {
			t.Fatalf("loaded %d entries", len(loaded))
		}
		if n <= MaxFrecencyEntries && len(loaded) != n {
			t.Fatalf("loaded %d of %d entries below the cap", len(loaded), n)
		}

		// Recording uses never grows the list past the cap and counts the path.
		for i, k := 0, rapid.IntRange(1, 5).Draw(t, "uses"); i < k; i++ {
			path := "/p/" + strconv.Itoa(rapid.IntRange(0, MaxFrecencyEntries+250).Draw(t, "path"))
			prev, had := f.Get(path)
			at := int64(2_000_000 + i)
			f.Record(path, at)
			got := f.Entries()
			if len(got) > MaxFrecencyEntries {
				t.Fatalf("%d entries after a use", len(got))
			}
			e, ok := f.Get(path)
			want := 1.0
			if had {
				want = prev.Frequency + 1
			}
			if !ok || e.Frequency != want || e.LastOpen != at || got[0].Path != path {
				t.Fatalf("after a use: %+v (had %v, %+v), newest %q", e, had, prev, got[0].Path)
			}
			seen := map[string]bool{}
			for _, x := range got {
				if seen[x.Path] {
					t.Fatalf("%s listed twice", x.Path)
				}
				seen[x.Path] = true
			}
		}
	})
}
