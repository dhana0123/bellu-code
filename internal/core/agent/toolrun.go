package agent

import (
	"context"
	"fmt"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// declinedText is the tool result of a call the user rejected without
// feedback. The turn ends after the step's other calls have settled.
const declinedText = "The user declined this tool call"

// toolScheduler runs the tool calls of one step. Every call starts in its
// own goroutine as soon as the stream delivers it, while the stream
// continues; there is no concurrency cap and no per-path lock. Join waits for
// all of them.
type toolScheduler struct {
	t      *turn
	specs  []provider.ToolSpec
	ctx    context.Context    // child of the turn context
	cancel context.CancelFunc // cancels running tools
	// ready is closed when calls may start (the step's start snapshot exists
	// or has failed). A call waits for it before it runs.
	ready <-chan struct{}

	wg       sync.WaitGroup
	mu       sync.Mutex
	declined bool // a call was rejected without feedback
}

func newToolScheduler(t *turn, specs []provider.ToolSpec, ready <-chan struct{}) *toolScheduler {
	ctx, cancel := context.WithCancel(t.ctx)
	if ready == nil {
		open := make(chan struct{})
		close(open)
		ready = open
	}
	return &toolScheduler{t: t, specs: specs, ctx: ctx, cancel: cancel, ready: ready}
}

// Submit starts the call of tp in its own goroutine. Its part already exists
// in the store with status pending.
func (s *toolScheduler) Submit(tp *liveTool) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				tp.finish(s.t, "error", "", fmt.Sprintf("tool %s failed: %v", tp.call.Name, r), nil)
			}
		}()
		select {
		case <-s.ready:
		case <-s.ctx.Done():
			return // left pending; the step records the abort
		}
		if s.t.runTool(s.ctx, tp, s.specs) {
			s.mu.Lock()
			s.declined = true
			s.mu.Unlock()
		}
	}()
}

// Cancel stops every running call; Join still waits for them.
func (s *toolScheduler) Cancel() { s.cancel() }

// Join waits for every started call and reports whether one was declined
// without feedback.
func (s *toolScheduler) Join() (declined bool) {
	s.wg.Wait()
	s.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.declined
}
