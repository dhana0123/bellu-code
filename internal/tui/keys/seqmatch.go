package keys

import (
	"sort"
	"time"
)

// SeqTimeout is how long a pending Key_Sequence waits for its next chord. It
// equals LeaderTimeout (Requirement 22.57).
const SeqTimeout = LeaderTimeout

// MatchKind is how a chord stream relates to the bound sequences of a context.
type MatchKind int

const (
	// NoMatch: no bound sequence starts with the chords.
	NoMatch MatchKind = iota
	// Prefix: a longer bound sequence starts with the chords. The chords wait.
	Prefix
	// Exact: the chords equal a bound sequence and no longer one continues them.
	Exact
)

func chordsEqual(a, b []Chord) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func chordsPrefix(full, head []Chord) bool {
	return len(full) > len(head) && chordsEqual(full[:len(head)], head)
}

// MatchSeq relates pending followed by chord to the non-leader bindings of ctx
// and the global context. It returns Exact with the action when the chords
// equal a bound sequence and no longer one continues them (a binding of ctx
// wins over a global one), Prefix when a longer sequence continues them, and
// NoMatch otherwise. Where the Composer can hold text input, a sequence that
// starts with a typing key is never matched.
func MatchSeq(res Resolved, ctx Context, pending []Chord, chord Chord) (MatchKind, Action) {
	want := make([]Chord, 0, len(pending)+1)
	want = append(want, pending...)
	want = append(want, chord)
	var exact Action
	var haveExact, exactSpecific, longer bool
	for _, b := range res.Bindings {
		if b.Ctx != ctx && b.Ctx != CtxGlobal {
			continue
		}
		for _, s := range b.Seqs {
			if s.Leader {
				continue
			}
			if composerContext(ctx) && s.IsSeq() && isTyping(s.Chord) {
				continue // see seqAllowed
			}
			full := s.Chords()
			switch {
			case chordsEqual(full, want):
				specific := b.Ctx == ctx
				if !haveExact || (specific && !exactSpecific) {
					exact, haveExact, exactSpecific = b.Action, true, specific
				}
			case chordsPrefix(full, want):
				longer = true
			}
		}
	}
	switch {
	case longer:
		return Prefix, ""
	case haveExact:
		return Exact, exact
	}
	return NoMatch, ""
}

// SeqPending holds the chords of a Key_Sequence that waits for its next chord.
// The zero value is idle. It is used by Machine and by views that look their
// own keys up.
type SeqPending struct {
	chords   []Chord
	ctx      Context
	deadline time.Time
}

// Active reports whether chords are pending in ctx at now. It drops chords
// that expired or belong to another context.
func (p *SeqPending) Active(ctx Context, now time.Time) bool {
	if len(p.chords) == 0 {
		return false
	}
	if p.ctx != ctx || !now.Before(p.deadline) {
		p.chords = nil
		return false
	}
	return true
}

// Chords returns a copy of the pending chords.
func (p *SeqPending) Chords() []Chord { return append([]Chord(nil), p.chords...) }

// Context returns the context of the pending chords.
func (p *SeqPending) Context() Context { return p.ctx }

// Deadline returns when the pending chords expire; the zero time when idle.
func (p *SeqPending) Deadline() time.Time {
	if len(p.chords) == 0 {
		return time.Time{}
	}
	return p.deadline
}

// Reset discards the pending chords.
func (p *SeqPending) Reset() { p.chords = nil }

// Expire discards chords whose deadline passed and reports whether it did.
func (p *SeqPending) Expire(now time.Time) bool {
	if len(p.chords) > 0 && !now.Before(p.deadline) {
		p.chords = nil
		return true
	}
	return false
}

// Step matches chord after the pending chords (or alone while idle). Exact
// ends the sequence, Prefix holds the chord and renews the deadline, NoMatch
// discards the pending chords.
func (p *SeqPending) Step(res Resolved, ctx Context, now time.Time, chord Chord) (MatchKind, Action) {
	p.Active(ctx, now)
	k, a := MatchSeq(res, ctx, p.chords, chord)
	if k == Prefix {
		p.chords = append(p.chords, chord)
		p.ctx = ctx
		p.deadline = now.Add(SeqTimeout)
	} else {
		p.chords = nil
	}
	return k, a
}

// Feed handles chord for a caller without a leader key: a chord that
// continues no pending sequence discards it and is handled alone, so nothing
// is lost.
func (p *SeqPending) Feed(res Resolved, ctx Context, now time.Time, chord Chord) (MatchKind, Action) {
	was := p.Active(ctx, now)
	k, a := p.Step(res, ctx, now, chord)
	if k == NoMatch && was {
		return p.Step(res, ctx, now, chord)
	}
	return k, a
}

// SeqContinuations lists the chords that continue the pending chords in ctx,
// each with the action of the binding it belongs to, sorted by key text, for
// the Which_Key_Panel.
func (r Resolved) SeqContinuations(ctx Context, pending []Chord) []Completion {
	if len(pending) == 0 {
		return nil
	}
	seen := map[Chord]int{}
	var out []Completion
	for _, b := range r.Bindings {
		if b.Ctx != ctx && b.Ctx != CtxGlobal {
			continue
		}
		for _, s := range b.Seqs {
			if s.Leader {
				continue
			}
			full := s.Chords()
			if !chordsPrefix(full, pending) {
				continue
			}
			next := full[len(pending)]
			c := Completion{Key: next.String(), Action: b.Action, Title: Title(b.Action)}
			if i, ok := seen[next]; ok {
				if b.Ctx == ctx && b.Ctx != CtxGlobal {
					out[i] = c
				}
				continue
			}
			seen[next] = len(out)
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
