package keys

import (
	"strings"
	"testing"
	"time"
)

func TestParseSeqSequences(t *testing.T) {
	q, err := ParseSeq("g g")
	if err != nil || !q.IsSeq() || q.Len() != 2 || q.String() != "g g" {
		t.Fatalf("g g: %+v %v", q, err)
	}
	r, err := ParseSeqList([]string{"g", "g"})
	if err != nil || !r.Equal(q) {
		t.Fatalf("list form %+v %v", r, err)
	}
	if back, err := ParseSeq(q.String()); err != nil || !back.Equal(q) {
		t.Fatalf("round trip %+v %v", back, err)
	}
	if _, err := ParseSeq("a b c d"); err != nil {
		t.Fatalf("four chords: %v", err)
	}
	if _, err := ParseSeq("a b c d e"); err == nil {
		t.Fatal("five chords accepted")
	}
	if _, err := ParseSeq("<leader>a b"); err == nil {
		t.Fatal("a leader sequence of two chords accepted")
	}
	if _, err := ParseSeqList(nil); err == nil {
		t.Fatal("empty list accepted")
	}
}

func TestDiffFirstDefaultsToTheSequence(t *testing.T) {
	r, diags := Resolve(Defaults(), nil)
	if len(diags) != 0 {
		t.Fatalf("diagnostics %v", diags)
	}
	if a, ok := r.Lookup(CtxDiff, mustSeq("g g")); !ok || a != ActDiffFirst {
		t.Fatalf("g g -> %q %v", a, ok)
	}
	if a, ok := r.Lookup(CtxDiff, mustSeq("home")); !ok || a != ActDiffFirst {
		t.Fatalf("home -> %q %v", a, ok)
	}
	if a, ok := r.Lookup(CtxDiff, mustSeq("g")); ok {
		t.Fatalf("a lone g runs %q", a)
	}
}

func TestJobsShowHasNoDefaultChord(t *testing.T) {
	n := 0
	for _, b := range Defaults() {
		if b.Action == ActJobsShow {
			n += len(b.Seqs)
		}
	}
	if n != 0 {
		t.Fatalf("%d default chords for %s", n, ActJobsShow)
	}
}

func TestMatchSeqKinds(t *testing.T) {
	r, _ := Resolve(Defaults(), nil)
	if k, _ := MatchSeq(r, CtxDiff, nil, ch("g")); k != Prefix {
		t.Fatalf("g: %v", k)
	}
	if k, a := MatchSeq(r, CtxDiff, []Chord{ch("g")}, ch("g")); k != Exact || a != ActDiffFirst {
		t.Fatalf("g g: %v %q", k, a)
	}
	if k, _ := MatchSeq(r, CtxDiff, []Chord{ch("g")}, ch("k")); k != NoMatch {
		t.Fatalf("g k: %v", k)
	}
	// a typing-key sequence never applies where the Composer holds text input
	if k, _ := MatchSeq(r, CtxSession, nil, ch("g")); k != NoMatch {
		t.Fatalf("g in the session: %v", k)
	}
}

func TestSeqRebindInComposerContextIsRejected(t *testing.T) {
	_, diags := Resolve(Defaults(), map[Action][]string{ActPalette: {"g g"}})
	found := false
	for _, d := range diags {
		if d.Kind == Invalid && d.Action == ActPalette && strings.Contains(d.Message, "typing key") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no diagnostic for a typing-key sequence in the session: %v", diags)
	}
	r, _ := Resolve(Defaults(), map[Action][]string{ActPalette: {"ctrl+g ctrl+g"}})
	if a, ok := r.Lookup(CtxGlobal, mustSeq("ctrl+g ctrl+g")); !ok || a != ActPalette {
		t.Fatalf("a control-key sequence was refused: %q %v", a, ok)
	}
}

func TestSeqPrefixConflictIsReported(t *testing.T) {
	_, diags := Resolve(Defaults(), map[Action][]string{ActDiffHunkNext: {"g"}})
	found := false
	for _, d := range diags {
		if d.Kind == Conflict && d.Context == CtxDiff && strings.Contains(d.Message, "start of the sequence") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no conflict for g and g g: %v", diags)
	}
}

func TestMachineSequenceHoldsExpiresAndFallsBack(t *testing.T) {
	r, _ := Resolve(Defaults(), nil)
	fc := &fakeClock{t: time.Unix(1000, 0)}
	m := NewMachine(r, fc.now)
	if got := m.Handle(CtxDiff, ch("g")); got.Outcome != Pending || !m.IsPending() {
		t.Fatalf("g: %+v", got)
	}
	if c := m.PendingIn(CtxDiff); len(c) != 1 || c[0].Key != "g" || c[0].Action != ActDiffFirst {
		t.Fatalf("continuations %+v", c)
	}
	if got := m.Handle(CtxDiff, ch("g")); got.Outcome != Run || got.Action != ActDiffFirst {
		t.Fatalf("g g: %+v", got)
	}
	// after 2 s the pending chord is gone and the next one is handled alone
	m.Handle(CtxDiff, ch("g"))
	fc.advance(SeqTimeout)
	if m.IsPending() {
		t.Fatal("still pending after the deadline")
	}
	if got := m.Handle(CtxDiff, ch("j")); got.Outcome != Run || got.Action != ActDiffDown {
		t.Fatalf("j after the deadline: %+v", got)
	}
	// a chord that continues nothing is handled alone
	m.Handle(CtxDiff, ch("g"))
	if got := m.Handle(CtxDiff, ch("j")); got.Outcome != Run || got.Action != ActDiffDown {
		t.Fatalf("g j: %+v", got)
	}
	// the leader still arms while a sequence waits
	m.Handle(CtxDiff, ch("g"))
	if got := m.Handle(CtxDiff, ch("ctrl+x")); got.Outcome != Armed {
		t.Fatalf("leader during a sequence: %+v", got)
	}
}
