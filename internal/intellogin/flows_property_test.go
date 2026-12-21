package intellogin

import (
	"testing"
	"time"

	"pgregory.net/rapid"
)

type p11Clock struct{ t time.Time }

func (c *p11Clock) now() time.Time { return c.t }

type p11Entry struct {
	verifier string
	created  time.Time
	seq      int
}

// Feature: bellu-intel-login, Property 11: Connect state is single use and expires
//
// **Validates: Requirements 10.1, 10.6**
func TestProperty11ConnectStateSingleUseAndExpires(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		clk := &p11Clock{t: time.Unix(1700000000, 0)}
		f := NewFlows(clk.now)
		names := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"}
		model := map[string]p11Entry{}
		seq := 0

		n := rapid.IntRange(1, 60).Draw(rt, "ops")
		for i := 0; i < n; i++ {
			switch rapid.IntRange(0, 2).Draw(rt, "op") {
			case 0: // start
				name := rapid.SampledFrom(names).Draw(rt, "state")
				v := rapid.String().Draw(rt, "verifier")
				f.PutState(name, v, "http://127.0.0.1/cb")
				for k, e := range model { // sweep expired
					if !clk.t.Before(e.created.Add(StateTTL)) {
						delete(model, k)
					}
				}
				delete(model, name)
				for len(model) >= MaxStates { // evict oldest
					oldest, min := "", int(^uint(0)>>1)
					for k, e := range model {
						if e.seq < min {
							oldest, min = k, e.seq
						}
					}
					delete(model, oldest)
				}
				seq++
				model[name] = p11Entry{verifier: v, created: clk.t, seq: seq}
			case 1: // time passes
				d := rapid.SampledFrom([]time.Duration{
					0, time.Second, time.Minute, StateTTL - time.Nanosecond, StateTTL, StateTTL + time.Second,
				}).Draw(rt, "advance")
				clk.t = clk.t.Add(d)
			case 2: // callback, possibly with an unknown state
				name := rapid.SampledFrom(append(append([]string{}, names...), "unknown-x", "")).Draw(rt, "cb")
				got, ok := f.Take(name)
				e, known := model[name]
				want := known && clk.t.Before(e.created.Add(StateTTL))
				if ok != want {
					rt.Fatalf("Take(%q) ok=%v, want %v", name, ok, want)
				}
				if ok && got.Verifier != e.verifier {
					rt.Fatalf("Take(%q) verifier=%q, want %q", name, got.Verifier, e.verifier)
				}
				delete(model, name)
				// A second callback with the same state is always rejected.
				if _, again := f.Take(name); again {
					rt.Fatalf("state %q accepted twice", name)
				}
			}
		}
	})
}
