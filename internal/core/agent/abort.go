package agent

import (
	"context"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// AbortGrace is the longest an aborted turn waits for running tool
// goroutines before it records the abort and goes idle (Requirement 9.5).
const AbortGrace = 2 * time.Second

// Interrupt aborts the running turn of the session. It cancels the turn
// context, which closes the provider response body and signals running
// tools; the turn then waits at most AbortGrace for tool goroutines, records
// outcome=aborted and publishes session.idle. It returns false, and changes
// nothing, when no turn is running.
func (r *Runner) Interrupt() bool {
	r.mu.Lock()
	t := r.t
	r.mu.Unlock()
	if t == nil {
		return false
	}
	t.cancel()
	return true
}

// graceTools runs each tool call in its own goroutine. After the turn
// context is cancelled it waits at most grace for the call to return, so a
// tool that ignores cancellation cannot hold the turn past the abort limit.
type graceTools struct {
	inner ToolExecutor
	grace time.Duration
}

func (g graceTools) Specs() []provider.ToolSpec { return g.inner.Specs() }

// Names forwards to the inner executor's names when it has them.
func (g graceTools) Names() []string {
	if n, ok := g.inner.(ToolNamer); ok {
		return n.Names()
	}
	specs := g.inner.Specs()
	out := make([]string, len(specs))
	for i, s := range specs {
		out[i] = s.Name
	}
	return out
}

func (g graceTools) Run(ctx context.Context, call provider.ToolCall, progress func(map[string]any)) (ToolOutput, error) {
	type result struct {
		out ToolOutput
		err error
	}
	ch := make(chan result, 1)
	go func() {
		out, err := g.inner.Run(ctx, call, progress)
		ch <- result{out, err}
	}()
	select {
	case res := <-ch:
		return res.out, res.err
	case <-ctx.Done():
	}
	timer := time.NewTimer(g.grace)
	defer timer.Stop()
	select {
	case res := <-ch:
		return res.out, res.err
	case <-timer.C:
		return ToolOutput{}, ctx.Err()
	}
}
