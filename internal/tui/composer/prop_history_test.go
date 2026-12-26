package composer

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

type hiClock struct{ t time.Time }

func (c *hiClock) Now() time.Time { return c.t }

// Feature: bellu-code-tui, Property 18: History navigation and drafts round-trip
// **Validates: Requirements 5.8, 5.13**
func TestHiHistoryNavigation(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		st := statefiles.NewMemory()
		h := NewHistory(st, "p")
		prompts := rapid.SliceOfN(rapid.StringMatching(`[a-c]{0,3}`), 0, 250).Draw(rt, "prompts")
		for _, p := range prompts {
			h.Add(p)
		}
		items := st.History("p")
		if len(items) > 100 {
			rt.Fatalf("retained %d > 100", len(items))
		}
		if len(prompts) > 0 && len(items) > 0 {
			// the newest retained entry is the last non-empty prompt
			var last string
			for _, p := range prompts {
				if p != "" {
					last = p
				}
			}
			if items[len(items)-1] != last {
				rt.Fatalf("newest %q want %q", items[len(items)-1], last)
			}
		}

		input := rapid.StringMatching(`[x-z]{0,4}`).Draw(rt, "input")
		cur := input
		pos := len(items) // model cursor
		steps := rapid.SliceOfN(rapid.Bool(), 0, 300).Draw(rt, "steps")
		for _, prev := range steps {
			var got string
			var ok bool
			if prev {
				got, ok = h.Previous(cur)
				if pos == 0 {
					if ok || got != cur {
						rt.Fatalf("oldest end changed input: %q ok=%v", got, ok)
					}
					continue
				}
				pos--
				if !ok || got != items[pos] {
					rt.Fatalf("prev got %q ok=%v want %q", got, ok, items[pos])
				}
			} else {
				got, ok = h.Next(cur)
				if pos >= len(items) {
					if ok || got != cur {
						rt.Fatalf("newest end changed input: %q ok=%v", got, ok)
					}
					continue
				}
				pos++
				want := input
				if pos < len(items) {
					want = items[pos]
				}
				if !ok || got != want {
					rt.Fatalf("next got %q ok=%v want %q", got, ok, want)
				}
			}
			cur = got
		}
		// Walking back to the newest end restores the original input.
		for {
			got, ok := h.Next(cur)
			if !ok {
				break
			}
			cur = got
		}
		if cur != input {
			rt.Fatalf("restored %q want %q", cur, input)
		}
	})
}

// Feature: bellu-code-tui, Property 18: History navigation and drafts round-trip
// **Validates: Requirements 5.8, 5.13**
func TestHiDraftsDebounceRestoreClear(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		st := statefiles.NewMemory()
		clk := &hiClock{t: time.Unix(1000, 0)}
		sessions := []string{"s1", "s2"}
		ds := map[string]*Drafts{}
		saved := map[string]string{}
		type pend struct {
			text  string
			last  time.Time
			dirty bool
		}
		pending := map[string]*pend{}
		for _, s := range sessions {
			ds[s] = NewDrafts(st, clk, s)
			pending[s] = &pend{}
		}
		n := rapid.IntRange(1, 60).Draw(rt, "n")
		for i := 0; i < n; i++ {
			s := rapid.SampledFrom(sessions).Draw(rt, "session")
			d, p := ds[s], pending[s]
			switch rapid.IntRange(0, 3).Draw(rt, "op") {
			case 0:
				txt := rapid.StringMatching(`[a-d]{0,5}`).Draw(rt, "text")
				d.Edit(txt)
				*p = pend{text: txt, last: clk.t, dirty: true}
			case 1:
				clk.t = clk.t.Add(time.Duration(rapid.IntRange(0, 1500).Draw(rt, "ms")) * time.Millisecond)
			case 2:
				did := d.Tick()
				want := p.dirty && clk.t.Sub(p.last) >= time.Second
				if did != want {
					rt.Fatalf("Tick=%v want %v (idle %v)", did, want, clk.t.Sub(p.last))
				}
				if want {
					saved[s] = p.text
					p.dirty = false
				}
			case 3:
				d.Clear()
				*p = pend{}
				delete(saved, s)
				if st.Draft(s) != "" {
					rt.Fatalf("draft not cleared")
				}
			}
			for _, o := range sessions {
				if got := NewDrafts(st, clk, o).Restore(); got != saved[o] {
					rt.Fatalf("restore %s = %q want %q", o, got, saved[o])
				}
			}
		}
	})
}
