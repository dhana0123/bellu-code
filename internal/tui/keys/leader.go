package keys

import (
	"sort"
	"time"
)

// LeaderTimeout is how long the machine stays armed after the leader key.
const LeaderTimeout = 2 * time.Second

// Outcome tells the caller what to do with a key press.
type Outcome int

const (
	// Forward: the key is not a shortcut; deliver it to the focused widget.
	Forward Outcome = iota
	// Run: execute Result.Action. The key is consumed.
	Run
	// Armed: the leader key was pressed. The key is consumed.
	Armed
	// Cancelled: a pending leader sequence ended without an action. The
	// pending key and the key that ended it are consumed and are never
	// forwarded to the Composer.
	Cancelled
	// Captured: a dialog is open and took the key. Nothing else sees it.
	Captured
	// Pending: the chord starts or continues a Key_Sequence that is not
	// complete yet (Requirement 22.57). The key is consumed and held until the
	// next chord or the 2 s deadline.
	Pending
)

// Result is the machine's answer for one key press.
type Result struct {
	Outcome Outcome
	Action  Action // set for Run, and for Captured when the dialog binds the key
}

// Clock returns the current time. It is injected so tests control time.
type Clock func() time.Time

// Machine is the leader state machine: Idle, or Armed with a deadline.
type Machine struct {
	res      Resolved
	now      Clock
	armed    bool
	deadline time.Time
	seq      SeqPending
}

// NewMachine creates an Idle machine. A nil clock uses time.Now.
func NewMachine(res Resolved, now Clock) *Machine {
	if now == nil {
		now = time.Now
	}
	return &Machine{res: res, now: now}
}

// SetResolved replaces the bindings and returns the machine to Idle.
func (m *Machine) SetResolved(res Resolved) {
	m.res = res
	m.armed = false
	m.seq.Reset()
}

// IsArmed reports whether a leader sequence is pending and not expired.
func (m *Machine) IsArmed() bool {
	return m.armed && m.now().Before(m.deadline)
}

// Deadline returns the pending deadline; the zero time when Idle.
func (m *Machine) Deadline() time.Time {
	if !m.armed {
		return m.seq.Deadline()
	}
	return m.deadline
}

// Tick expires a pending leader sequence whose deadline has passed and
// reports whether it did. Callers invoke it from a timer.
func (m *Machine) Tick() bool {
	if m.armed && !m.now().Before(m.deadline) {
		m.armed = false
		return true
	}
	return m.seq.Expire(m.now())
}

// Reset discards any pending leader key.
func (m *Machine) Reset() {
	m.armed = false
	m.seq.Reset()
}

// IsPending reports whether Key_Sequence chords are held and not expired.
func (m *Machine) IsPending() bool {
	return len(m.seq.chords) > 0 && m.now().Before(m.seq.deadline)
}

// Handle processes one key press in ctx.
//
// In the dialog context every key is captured: the machine never arms,
// session shortcuts do not run, and only dialog bindings produce an action.
// Opening a dialog discards a pending leader key.
func (m *Machine) Handle(ctx Context, c Chord) Result {
	if ctx == CtxDialog {
		m.armed = false
		m.seq.Reset()
		a, _ := m.res.LookupExact(CtxDialog, KeySeq{Chord: c})
		return Result{Outcome: Captured, Action: a}
	}
	return m.handle(ctx, c)
}

// HandleLeaderDialog processes one key press while a dialog that keeps the
// leader open is topmost (the terminal panel, which the reference shows as a
// pane). The leader key arms the machine and the next chord resolves as a
// leader sequence in ctx; every other key is captured as in Handle(CtxDialog).
func (m *Machine) HandleLeaderDialog(ctx Context, c Chord) Result {
	if m.armed {
		return m.handle(ctx, c)
	}
	if c == m.res.Leader() {
		m.seq.Reset()
		m.armed = true
		m.deadline = m.now().Add(LeaderTimeout)
		return Result{Outcome: Armed}
	}
	return m.Handle(CtxDialog, c)
}

func (m *Machine) handle(ctx Context, c Chord) Result {
	if m.armed {
		expired := !m.now().Before(m.deadline)
		m.armed = false
		if expired {
			return Result{Outcome: Cancelled}
		}
		if a, ok := m.res.Lookup(ctx, KeySeq{Leader: true, Chord: c}); ok {
			return Result{Outcome: Run, Action: a}
		}
		return Result{Outcome: Cancelled}
	}
	if m.seq.Active(ctx, m.now()) {
		// A chord that continues no pending sequence discards it and is
		// handled alone below.
		switch k, a := m.seq.Step(m.res, ctx, m.now(), c); k {
		case Exact:
			return Result{Outcome: Run, Action: a}
		case Prefix:
			return Result{Outcome: Pending}
		}
	}
	if c == m.res.Leader() {
		m.seq.Reset()
		m.armed = true
		m.deadline = m.now().Add(LeaderTimeout)
		return Result{Outcome: Armed}
	}
	switch k, a := m.seq.Step(m.res, ctx, m.now(), c); k {
	case Exact:
		return Result{Outcome: Run, Action: a}
	case Prefix:
		return Result{Outcome: Pending}
	}
	if a, ok := m.res.Lookup(ctx, KeySeq{Chord: c}); ok {
		return Result{Outcome: Run, Action: a}
	}
	return Result{Outcome: Forward}
}

// Completion is one second key that completes a pending leader sequence.
type Completion struct {
	Key    string // the second chord, for example "n" or "ctrl+z"
	Action Action
	Title  string // action title for the which-key panel
}

// Completions lists the second keys that complete a leader sequence in ctx,
// sorted by key text. Context-specific bindings win over global ones for the
// same key.
func (r Resolved) Completions(ctx Context) []Completion {
	seen := map[Chord]int{}
	var out []Completion
	for _, b := range r.Bindings {
		if b.Ctx != ctx && b.Ctx != CtxGlobal {
			continue
		}
		for _, s := range b.Seqs {
			if !s.Leader {
				continue
			}
			c := Completion{Key: s.Chord.String(), Action: b.Action, Title: Title(b.Action)}
			if i, ok := seen[s.Chord]; ok {
				if b.Ctx == ctx && b.Ctx != CtxGlobal {
					out[i] = c
				}
				continue
			}
			seen[s.Chord] = len(out)
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// PendingIn returns the completions of the pending leader sequence in ctx,
// or nil while the machine is not armed (or the sequence expired).
func (m *Machine) PendingIn(ctx Context) []Completion {
	if ctx == CtxDialog {
		return nil
	}
	if m.IsPending() && m.seq.ctx == ctx {
		return m.res.SeqContinuations(ctx, m.seq.chords)
	}
	if !m.IsArmed() {
		return nil
	}
	return m.res.Completions(ctx)
}

// Pending returns the completions of the pending leader sequence across the
// home and session contexts, for the which-key panel. It is nil while Idle.
func (m *Machine) Pending() []Completion {
	if m.IsPending() {
		return m.res.SeqContinuations(m.seq.ctx, m.seq.chords)
	}
	if !m.IsArmed() {
		return nil
	}
	home := m.res.Completions(CtxHome)
	seen := map[string]bool{}
	for _, c := range home {
		seen[c.Key] = true
	}
	for _, c := range m.res.Completions(CtxSession) {
		if !seen[c.Key] {
			home = append(home, c)
		}
	}
	sort.SliceStable(home, func(i, j int) bool { return home[i].Key < home[j].Key })
	return home
}
