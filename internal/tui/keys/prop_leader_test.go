package keys

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

var ldKeyPool = []string{
	"ctrl+x", "ctrl+p", "n", "u", "z", "a", "q", "enter", "tab", "esc",
	"pgup", "ctrl+u", "m", "t", "l", "b", "y", "1",
}

func ldChord(t *rapid.T, label string) Chord {
	s := rapid.SampledFrom(ldKeyPool).Draw(t, label)
	q, err := ParseSeq(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return q.Chord
}

// Feature: bellu-code-tui, Property 39: Leader sequences complete or cancel without leaking keys
//
// **Validates: Requirements 12.10**
func TestPropLeaderSequences(tt *testing.T) {
	res, _ := Resolve(Defaults(), nil)
	termtest.Check(tt, func(t *rapid.T) {
		fc := &fakeClock{t: time.Unix(1000, 0)}
		m := NewMachine(res, fc.now)

		armed := false
		var deadline time.Time

		n := rapid.IntRange(1, 40).Draw(t, "n")
		for i := 0; i < n; i++ {
			delayMs := rapid.SampledFrom([]int{0, 1, 500, 1999, 2000, 2001, 5000}).Draw(t, "delayMs")
			ctx := rapid.SampledFrom([]Context{CtxHome, CtxSession}).Draw(t, "ctx")
			c := ldChord(t, "chord")
			fc.advance(time.Duration(delayMs) * time.Millisecond)

			got := m.Handle(ctx, c)

			switch {
			case armed:
				armed = false
				if !fc.now().Before(deadline) {
					if got.Outcome != Cancelled {
						t.Fatalf("key at/after deadline: %+v", got)
					}
					break
				}
				if want, ok := res.Lookup(ctx, KeySeq{Leader: true, Chord: c}); ok {
					if got.Outcome != Run || got.Action != want {
						t.Fatalf("matching key: got %+v want Run %q", got, want)
					}
				} else if got.Outcome != Cancelled {
					t.Fatalf("non-matching key: %+v", got)
				}
			case c == res.Leader():
				if got.Outcome != Armed {
					t.Fatalf("leader while idle: %+v", got)
				}
				armed = true
				deadline = fc.now().Add(LeaderTimeout)
			default:
				if want, ok := res.Lookup(ctx, KeySeq{Chord: c}); ok {
					if got.Outcome != Run || got.Action != want {
						t.Fatalf("idle bound key: got %+v want Run %q", got, want)
					}
				} else if got.Outcome != Forward {
					t.Fatalf("idle unbound key: %+v", got)
				}
			}

			// The leader and any cancelling key are never forwarded; the only
			// Forward outcomes come from Idle keys.
			if got.Outcome == Forward && armed {
				t.Fatalf("forwarded while armed: %+v", got)
			}
			if m.IsArmed() != (armed && fc.now().Before(deadline)) {
				t.Fatalf("IsArmed mismatch")
			}
		}
	})
}
