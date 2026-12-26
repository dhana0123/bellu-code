package keys

// Gap tests of task 23.35 for the Key_Sequences of Requirements 22.56 to 22.58
// with an injected clock: the edge of the 2 s timeout, a sequence of three
// chords, a sequence that is bound twice, the pending deadline the root
// schedules its tick from, and the startup report of a shadowed binding.
// seq_test.go holds the happy path of `g g`, the 4-chord limit and the Composer
// rule.

import (
	"strings"
	"testing"
	"time"
)

func TestSeqTimeoutEdgeUsesTheInjectedClock(t *testing.T) {
	m, fc, _ := newTestMachine(nil)
	if r := m.Handle(CtxDiff, ch("g")); r.Outcome != Pending {
		t.Fatalf("g: %+v", r)
	}
	want := fc.now().Add(SeqTimeout)
	if got := m.Deadline(); !got.Equal(want) {
		t.Fatalf("deadline %v, want %v", got, want)
	}
	// One millisecond before the deadline the chord is still held.
	fc.advance(SeqTimeout - time.Millisecond)
	if !m.IsPending() || m.Tick() {
		t.Fatal("the pending chord expired early")
	}
	if r := m.Handle(CtxDiff, ch("g")); r.Outcome != Run || r.Action != ActDiffFirst {
		t.Fatalf("g g just before the deadline: %+v", r)
	}
	// At the deadline the chord is discarded: the tick reports it and the next
	// `g` starts a new sequence instead of finishing the old one.
	m.Handle(CtxDiff, ch("g"))
	fc.advance(SeqTimeout)
	if !m.Tick() {
		t.Fatal("Tick did not report the expired chord")
	}
	if m.IsPending() || !m.Deadline().IsZero() {
		t.Fatalf("still pending after the tick, deadline %v", m.Deadline())
	}
	if r := m.Handle(CtxDiff, ch("g")); r.Outcome != Pending {
		t.Fatalf("g after the expiry should start again: %+v", r)
	}
}

func TestSeqOfThreeChordsRunsOnlyWhenComplete(t *testing.T) {
	m, fc, _ := newTestMachine(map[Action][]string{ActDiffHunkNext: {"z a b"}})
	for i, k := range []string{"z", "a"} {
		if r := m.Handle(CtxDiff, ch(k)); r.Outcome != Pending {
			t.Fatalf("chord %d (%s): %+v", i+1, k, r)
		}
		fc.advance(time.Second) // each chord restarts the wait
	}
	if c := m.PendingIn(CtxDiff); len(c) != 1 || c[0].Key != "b" || c[0].Action != ActDiffHunkNext {
		t.Fatalf("continuations %+v", c)
	}
	if r := m.Handle(CtxDiff, ch("b")); r.Outcome != Run || r.Action != ActDiffHunkNext {
		t.Fatalf("z a b: %+v", r)
	}
	if m.IsPending() {
		t.Fatal("a completed sequence left a chord pending")
	}
	// A wrong middle chord discards the pending ones and is handled alone.
	m.Handle(CtxDiff, ch("z"))
	if r := m.Handle(CtxDiff, ch("j")); r.Outcome != Run || r.Action != ActDiffDown {
		t.Fatalf("z j: %+v", r)
	}
}

func TestSeqPendingChordsDoNotSurviveAContextWithoutThem(t *testing.T) {
	m, _, _ := newTestMachine(nil)
	m.Handle(CtxDiff, ch("g"))
	// The session context (where the Composer types) binds no sequence: `g`
	// there is plain typing and is forwarded.
	if r := m.Handle(CtxSession, ch("g")); r.Outcome != Forward {
		t.Fatalf("g in the session context: %+v", r)
	}
	if m.IsPending() {
		t.Fatal("a chord stayed pending after the focus moved out of the Diff_Viewer")
	}
}

func TestSeqShadowReportNamesBothBindingsAndKeepsThem(t *testing.T) {
	res, diags := Resolve(Defaults(), map[Action][]string{ActDiffHunkNext: {"g"}})
	var msg string
	for _, d := range diags {
		if d.Kind == Conflict && strings.Contains(d.Message, "start of the sequence") {
			msg = d.Message
		}
	}
	for _, want := range []string{string(ActDiffHunkNext), string(ActDiffFirst), "g g", "never runs"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("report %q lacks %q", msg, want)
		}
	}
	// Both bindings stay in the table; the held chord wins at run time.
	if a, ok := res.Lookup(CtxDiff, mustSeq("g g")); !ok || a != ActDiffFirst {
		t.Fatalf("g g: %q %v", a, ok)
	}
	if a, ok := res.Lookup(CtxDiff, mustSeq("g")); !ok || a != ActDiffHunkNext {
		t.Fatalf("g: %q %v", a, ok)
	}
	m := NewMachine(res, func() time.Time { return time.Unix(1000, 0) })
	if r := m.Handle(CtxDiff, ch("g")); r.Outcome != Pending {
		t.Fatalf("the sequence must hold the chord: %+v", r)
	}
}
