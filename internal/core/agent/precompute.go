package agent

import (
	"context"
	"math"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Background precompute (compaction.precompute). Near the Ceiling the Runner
// summarises, off the step's path, everything before the latest measured
// response. That prefix was just sent, so the summary request reads it from
// the provider's prompt cache. The summary is held, not stored: an automatic
// compaction that becomes due later uses it instead of writing a new one,
// when it still matches the history and the messages after it are short.
const (
	// PrecomputeLead is how many tokens below the Ceiling the background
	// summary starts, at most half the distance from the cycle start.
	PrecomputeLead = 60_000
	// PrecomputeTailShare is the largest share of the compaction budget the
	// messages after a held summary may take for the summary to be used.
	PrecomputeTailShare = 0.4
	// PrecomputeMaxFailure is the number of failed background summaries
	// after which none starts until the next compaction.
	PrecomputeMaxFailure = 2
	// CacheLife is how long a provider keeps a prompt cache entry.
	CacheLife = 5 * time.Minute
	// CacheMargin is the least cache life that must be left for a
	// background summary to start.
	CacheMargin = 30 * time.Second
)

// precompute is the background summary of one session. The fields after
// done are written by its goroutine before done is closed.
type precompute struct {
	// base identifies the start of the history the summary continues: the
	// earlier summary and the first message after it.
	base string
	// model is the "provider/model" of the summary.
	model string
	// keep is the id of the first message after the summarised ones (the
	// response the prefix was measured by); through is the message before.
	keep, through string
	// tailLimit is the largest tail, in tokens, the summary is used beside.
	tailLimit int
	// failures counts the failed summaries since the last compaction, this
	// one included once it has failed.
	failures int
	cancel   context.CancelFunc
	done     chan struct{}

	summary string
	err     error
}

// finished reports whether the goroutine has returned.
func (p *precompute) finished() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// failed reports whether the goroutine has returned with an error.
func (p *precompute) failed() bool { return p.finished() && p.err != nil }

// index returns the position of p.keep in h, or -1 when the summary no
// longer describes h: a compaction or revert changed its start, the model
// changed, or the message is gone.
func (p *precompute) index(h CompactedHistory, model string) int {
	if p.base != historyBase(h) || p.model != model {
		return -1
	}
	for i, m := range h.messages {
		if m.Message.ID == p.keep {
			return i
		}
	}
	return -1
}

// historyBase identifies the start of a compacted history.
func historyBase(h CompactedHistory) string {
	first := ""
	if len(h.messages) > 0 {
		first = h.messages[0].Message.ID
	}
	return first + "\x00" + h.Summary
}

// measured reports whether m is a response with a reported prompt size.
func measured(m session.Message) bool {
	return m.Role == session.RoleAssistant && m.TokensInput != nil && *m.TokensInput > 0
}

// tailTokens estimates h.messages[i:] at len(bytes)/4.
func tailTokens(h CompactedHistory, i int) int {
	n := 0
	for _, m := range h.messages[i:] {
		n += contentBytes(m)
	}
	return n / 4
}

// precomputeStart returns the estimate at which a background summary
// starts: ceiling − min(PrecomputeLead, (ceiling − cycleStart)/2).
func precomputeStart(ceiling float64, cycleStart int) float64 {
	return ceiling - math.Min(PrecomputeLead, (ceiling-float64(cycleStart))/2)
}

func (r *Runner) now() time.Time {
	if r.d.Now != nil {
		return r.d.Now()
	}
	return time.Now()
}

// maybePrecompute starts the background summary of h when
// compaction.precompute and compaction.auto are on, the window is known, the
// estimate est has reached the start point but not the Ceiling, and at least
// CacheMargin of the latest response's cache life is left. A held summary
// that still fits is kept; one that no longer fits is replaced, unless it
// already ends at the latest response or PrecomputeMaxFailure summaries
// have failed since the last compaction.
func (t *turn) maybePrecompute(h CompactedHistory, est int, providerID, model string) {
	cs := t.compaction()
	if !cs.Precompute || !cs.Auto {
		return
	}
	ceiling := cs.Ceiling(t.in.ContextLimit)
	if math.IsInf(ceiling, 1) || float64(est) > ceiling {
		return
	}
	first, anchor := -1, -1
	for i, m := range h.messages {
		if measured(m.Message) {
			if first < 0 {
				first = i
			}
			anchor = i
		}
	}
	if anchor <= 0 {
		return
	}
	cycleStart := int(*h.messages[first].Message.TokensInput)
	if float64(est) < precomputeStart(ceiling, cycleStart) {
		return
	}
	am := h.messages[anchor].Message
	// The cache holds the prefix only for the model that answered last, and
	// only for CacheLife after that response.
	if am.ProviderID != providerID || am.ModelID != model {
		return
	}
	r := t.r
	age := r.now().Sub(time.UnixMilli(am.TimeCreated))
	if age > CacheLife-CacheMargin {
		return
	}

	r.pmu.Lock()
	defer r.pmu.Unlock()
	if r.preOff {
		return
	}
	failures := 0
	if p := r.pre; p != nil {
		i := p.index(h, t.in.Model)
		if i >= 0 && !p.failed() && tailTokens(h, i) <= p.tailLimit {
			return
		}
		// A summary up to the same response would repeat the same request.
		if i >= 0 && (p.keep == am.ID || p.failures >= PrecomputeMaxFailure) {
			return
		}
		failures = p.failures
		p.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &precompute{
		base: historyBase(h), model: t.in.Model,
		keep: am.ID, through: h.messages[anchor-1].Message.ID,
		tailLimit: int(math.Floor(float64(cs.Cap(t.in.ContextLimit)) * PrecomputeTailShare)),
		failures:  failures, cancel: cancel, done: make(chan struct{}),
	}
	r.pre = p
	// A copy of the turn: the goroutine outlives the step, whose turn
	// changes its input when it resolves the model.
	bt := &turn{r: r, in: t.in}
	prior, msgs, target := h.Summary, h.messages[:anchor], cs.Cap(t.in.ContextLimit)
	go func() {
		s, err := bt.summarise(ctx, prior, msgs, target)
		r.pmu.Lock()
		p.summary, p.err = s, err
		// A cancelled summary (new prompt, stop) is not a failure.
		if err != nil && ctx.Err() == nil {
			p.failures++
		}
		r.pmu.Unlock()
		close(p.done)
	}()
}

// takePrecompute removes the held summary of the session and returns it,
// or nil. Every compaction takes it, so failures count from there again.
func (r *Runner) takePrecompute() *precompute {
	r.pmu.Lock()
	defer r.pmu.Unlock()
	p := r.pre
	r.pre = nil
	return p
}

// usePrecomputed returns the held summary p and the id of the last message
// it covers when it still describes h and the messages after it estimate
// at most PrecomputeTailShare of target. It waits for a summary still being
// written. ok is false, with the background work stopped, when the summary
// cannot be used; err is set only when ctx ends first.
func (t *turn) usePrecomputed(ctx context.Context, p *precompute, h CompactedHistory, target int) (summary, through string, ok bool, err error) {
	i := p.index(h, t.in.Model)
	if i < 0 || tailTokens(h, i) > int(math.Floor(float64(target)*PrecomputeTailShare)) {
		p.cancel()
		return "", "", false, nil
	}
	select {
	case <-p.done:
	case <-ctx.Done():
		p.cancel()
		return "", "", false, ctx.Err()
	}
	t.r.pmu.Lock()
	defer t.r.pmu.Unlock()
	if p.err != nil {
		return "", "", false, nil
	}
	return p.summary, p.through, true, nil
}

// StopPrecompute stops the background summary of the session and starts
// no new one. It is called when the session is deleted and by Shutdown.
func (r *Runner) StopPrecompute() {
	r.pmu.Lock()
	defer r.pmu.Unlock()
	r.preOff = true
	if r.pre != nil {
		r.pre.cancel()
		r.pre = nil
	}
}

// precomputeAtIdle starts the background summary when the session goes idle
// after a completed turn: the history is read like a step reads it, and the
// same start rules apply (maybePrecompute). The caller holds r.mu, so a
// prompt cannot arrive between the read and the start.
func (r *Runner) precomputeAtIdle(t *turn) {
	if r.d.Store == nil || t.in.Model == "" {
		return
	}
	ctx := context.Background()
	history, err := r.d.Store.Messages(ctx, r.d.SessionID)
	if err != nil {
		return
	}
	if sess, err := r.d.Store.GetSession(ctx, r.d.SessionID); err == nil {
		history = session.Visible(history, sess.Revert)
	}
	h := FromLastCompaction(history)
	providerID, model := splitModel(t.in.Model)
	t.maybePrecompute(h, EstimateTokens(h), providerID, model)
}

// cancelPrecompute stops a background summary that is still running and
// drops it. A finished summary stays held for the next compaction. It is
// called when a prompt arrives.
func (r *Runner) cancelPrecompute() {
	r.pmu.Lock()
	defer r.pmu.Unlock()
	if p := r.pre; p != nil && !p.finished() {
		p.cancel()
		r.pre = nil
	}
}

// PrecomputeError returns the error of the held background summary when it
// failed, else nil. The session stays usable: the next compaction writes
// its own summary.
func (r *Runner) PrecomputeError() error {
	r.pmu.Lock()
	defer r.pmu.Unlock()
	if r.pre != nil && r.pre.finished() {
		return r.pre.err
	}
	return nil
}
