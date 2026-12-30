package keys

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: tui-reference-consistency, Property: leader timeout and esc cancel
//
// **Validates: Requirements 6.5, 6.8**
func TestPropLeaderTimeoutAndEscCancel(tt *testing.T) {
	res, _ := Resolve(Defaults(), nil)
	termtest.Check(tt, func(t *rapid.T) {
		ctx := rapid.SampledFrom([]Context{CtxHome, CtxSession}).Draw(t, "ctx")
		var valid []Completion
		for _, c := range res.Completions(ctx) {
			if c.Key != "esc" && c.Key != "backspace" {
				valid = append(valid, c)
			}
		}
		if len(valid) == 0 {
			t.Fatal("no leader completions")
		}
		timeoutMs := rapid.IntRange(100, 10000).Draw(t, "timeoutMs")
		timeout := time.Duration(timeoutMs) * time.Millisecond
		waitMs := rapid.OneOf(
			rapid.IntRange(0, 12000),
			rapid.SampledFrom([]int{timeoutMs - 1, timeoutMs, timeoutMs + 1}),
		).Draw(t, "waitMs")
		if waitMs < 0 {
			waitMs = 0
		}
		wait := time.Duration(waitMs) * time.Millisecond
		second := rapid.SampledFrom(valid).Draw(t, "second")
		end := rapid.SampledFrom([]string{"second", "esc", "backspace", "unmatched"}).Draw(t, "end")

		fc := &fakeClock{t: time.Unix(1000, 0)}
		m := NewMachine(res, fc.now)
		m.SetTimeout(timeout)
		if got := m.Handle(ctx, res.Leader()); got.Outcome != Armed {
			t.Fatalf("leader: %+v", got)
		}
		if m.WhichKeyOpen() {
			t.Fatal("panel open right after the leader key")
		}
		fc.advance(wait)
		m.Tick()
		elapsed := wait >= timeout
		if m.WhichKeyOpen() != elapsed {
			t.Fatalf("wait %v timeout %v: panel open=%v", wait, timeout, m.WhichKeyOpen())
		}
		if !m.IsArmed() {
			t.Fatalf("wait %v timeout %v: machine disarmed without a key", wait, timeout)
		}
		var key Chord
		switch end {
		case "second":
			key = ch(second.Key)
		case "unmatched":
			// a key that completes no leader sequence in this context
			for _, k := range ldKeyPool {
				c := ch(k)
				if k == "esc" {
					continue
				}
				if _, ok := res.Lookup(ctx, KeySeq{Leader: true, Chord: c}); !ok {
					key = c
					break
				}
			}
			if key == (Chord{}) {
				t.Skip("no unmatched key")
			}
		default:
			key = ch(end)
		}
		got := m.Handle(ctx, key)
		switch end {
		case "second":
			if got.Outcome != Run || got.Action != second.Action {
				t.Fatalf("second key %q: got %+v want Run %q", second.Key, got, second.Action)
			}
		default:
			if got.Outcome != Cancelled || got.Action != "" {
				t.Fatalf("%s: got %+v want Cancelled with no action", end, got)
			}
		}
		if m.IsArmed() || m.WhichKeyOpen() {
			t.Fatalf("%s: pending state or panel remains", end)
		}
	})
}
