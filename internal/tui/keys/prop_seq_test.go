package keys

import (
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

const sqCtx Context = "seqprop"

var sqPool = []string{"a", "b", "c", "d"}

func sqSeqs(t *rapid.T) (Resolved, map[string]Action) {
	n := rapid.IntRange(1, 6).Draw(t, "bindings")
	bound := map[string]Action{}
	var bs []Binding
	for i := 0; i < n; i++ {
		l := rapid.IntRange(1, MaxSeqLen).Draw(t, "len")
		parts := make([]string, l)
		for j := range parts {
			parts[j] = rapid.SampledFrom(sqPool).Draw(t, "chord")
		}
		text := strings.Join(parts, " ")
		if _, dup := bound[text]; dup {
			continue
		}
		q, err := ParseSeq(text)
		if err != nil {
			t.Fatalf("parse %q: %v", text, err)
		}
		a := Action("test.seq." + text)
		bound[text] = a
		bs = append(bs, Binding{Action: a, Ctx: sqCtx, Seqs: []KeySeq{q}})
	}
	return Resolved{Bindings: bs}, bound
}

// sqOracle decides what the chords full do: the action when they equal a bound
// sequence that no longer one continues, held when a longer one continues them,
// nothing otherwise.
func sqOracle(bound map[string]Action, full []string) (kind MatchKind, a Action) {
	text := strings.Join(full, " ")
	for k := range bound {
		if strings.HasPrefix(k, text+" ") {
			return Prefix, ""
		}
	}
	if a, ok := bound[text]; ok {
		return Exact, a
	}
	return NoMatch, ""
}

// Feature: bellu-code-tui, Property 87: Key sequences resolve to the bound action or fall back
//
// **Validates: Requirements 22.56, 22.57, 22.58**
func TestPropKeySequencesResolveOrFallBack(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		res, bound := sqSeqs(t)
		fc := &fakeClock{t: time.Unix(1000, 0)}
		m := NewMachine(res, fc.now)
		var pending []string
		var last time.Time
		steps := rapid.IntRange(1, 40).Draw(t, "steps")
		for i := 0; i < steps; i++ {
			fc.advance(time.Duration(rapid.SampledFrom([]int{0, 1, 500, 1999, 2000, 3000}).Draw(t, "delayMs")) * time.Millisecond)
			key := rapid.SampledFrom(sqPool).Draw(t, "key")
			if len(pending) > 0 && !fc.now().Before(last.Add(2*time.Second)) {
				pending = nil // a pending sequence older than 2 s is discarded
			}
			got := m.Handle(sqCtx, ch(key))

			kind, a := sqOracle(bound, append(append([]string(nil), pending...), key))
			if kind == NoMatch && len(pending) > 0 {
				// the chord continues nothing: handled alone, nothing lost
				kind, a = sqOracle(bound, []string{key})
			}
			switch kind {
			case Prefix:
				if got.Outcome != Pending {
					t.Fatalf("pending %v + %q: got %+v, want Pending", pending, key, got)
				}
				if len(pending) > 0 && sqPrefixOf(bound, append(append([]string(nil), pending...), key)) {
					pending = append(pending, key)
				} else {
					pending = []string{key}
				}
				last = fc.now()
			case Exact:
				if got.Outcome != Run || got.Action != a {
					t.Fatalf("pending %v + %q: got %+v, want Run %s", pending, key, got, a)
				}
				pending = nil
			default:
				if got.Outcome != Forward {
					t.Fatalf("pending %v + %q: got %+v, want Forward", pending, key, got)
				}
				pending = nil
			}
			if m.IsPending() != (len(pending) > 0) {
				t.Fatalf("IsPending %v with pending %v", m.IsPending(), pending)
			}
		}
	})
}

func sqPrefixOf(bound map[string]Action, full []string) bool {
	k, _ := sqOracle(bound, full)
	return k == Prefix
}

// Feature: bellu-code-tui, Property 87: a context that binds no sequence never holds a pending chord
//
// **Validates: Requirements 22.57, 22.58**
func TestPropContextWithoutSequencesNeverHoldsChords(tt *testing.T) {
	res, _ := Resolve(Defaults(), nil)
	termtest.Check(tt, func(t *rapid.T) {
		fc := &fakeClock{t: time.Unix(1000, 0)}
		m := NewMachine(res, fc.now)
		for i, n := 0, rapid.IntRange(1, 30).Draw(t, "n"); i < n; i++ {
			ctx := rapid.SampledFrom([]Context{CtxHome, CtxSession, CtxGlobal}).Draw(t, "ctx")
			c := ldChord(t, "chord")
			if c == res.Leader() {
				continue
			}
			m.Handle(ctx, c)
			if m.IsPending() {
				t.Fatalf("%s holds %v after %v", ctx, m.seq.Chords(), c)
			}
		}
	})
}
