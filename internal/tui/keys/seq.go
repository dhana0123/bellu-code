package keys

import (
	"fmt"
	"unicode/utf8"
)

// MaxSeqLen is the most chords one Key_Sequence binding holds (Requirement 22.56).
const MaxSeqLen = 4

// ParseSeqList builds a binding from a list of chords, each written as
// ParseChord reads it: ["g", "g"] is the sequence `g g`. A single chord is an
// ordinary one-chord binding. The list holds at most MaxSeqLen chords.
func ParseSeqList(chords []string) (KeySeq, error) {
	if len(chords) == 0 {
		return KeySeq{}, fmt.Errorf("empty key")
	}
	if len(chords) > MaxSeqLen {
		return KeySeq{}, fmt.Errorf("a key sequence has at most %d chords, got %d", MaxSeqLen, len(chords))
	}
	var q KeySeq
	for i, s := range chords {
		c, err := ParseChord(s)
		if err != nil {
			return KeySeq{}, err
		}
		if i == 0 {
			q.Chord = c
		} else {
			q.Tail = append(q.Tail, c)
		}
	}
	return q, nil
}

// Chords returns every chord of a non-leader sequence in order. For a leader
// sequence it returns the chord after the leader.
func (q KeySeq) Chords() []Chord {
	out := make([]Chord, 0, 1+len(q.Tail))
	out = append(out, q.Chord)
	return append(out, q.Tail...)
}

// Len is the number of chords after the leader (1 for a chord or a leader
// sequence).
func (q KeySeq) Len() int { return 1 + len(q.Tail) }

// IsSeq reports whether q is a multi-chord, non-leader sequence.
func (q KeySeq) IsSeq() bool { return !q.Leader && len(q.Tail) > 0 }

// Equal reports whether two sequences hold the same chords and leader flag.
func (q KeySeq) Equal(o KeySeq) bool {
	if q.Leader != o.Leader || q.Chord != o.Chord || len(q.Tail) != len(o.Tail) {
		return false
	}
	for i := range q.Tail {
		if q.Tail[i] != o.Tail[i] {
			return false
		}
	}
	return true
}

// isTyping reports whether c is a key that types text: a single character
// or space without ctrl or alt.
func isTyping(c Chord) bool {
	if c.Ctrl || c.Alt {
		return false
	}
	return c.Key == "space" || utf8.RuneCountInString(c.Key) == 1
}

// composerContext reports whether the Composer can hold text input focus in
// ctx. Global bindings apply there too.
func composerContext(ctx Context) bool {
	return ctx == CtxGlobal || ctx == CtxHome || ctx == CtxSession
}

// seqAllowed reports whether the sequences may be bound in ctx. A multi-chord
// sequence that starts with a typing key never applies where the Composer can
// hold text input, so letters typed there never start a sequence
// (Requirement 22.58).
func seqAllowed(ctx Context, seqs []KeySeq) (KeySeq, bool) {
	if !composerContext(ctx) {
		return KeySeq{}, true
	}
	for _, s := range seqs {
		if s.IsSeq() && isTyping(s.Chord) {
			return s, false
		}
	}
	return KeySeq{}, true
}

func seqNotAllowedMsg(a Action, ctx Context, s KeySeq) string {
	return fmt.Sprintf("key sequence %q for %s starts with a typing key, which the Composer in %s needs; keeping default",
		s.String(), a, ctx)
}
