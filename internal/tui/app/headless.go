package app

import (
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// Headless drives a Model without a terminal or a Bubble Tea program, so it
// satisfies termtest.Model. Send runs the message and everything it causes to
// quiescence: effects run inline through the runner and their results are fed
// back, frame ticks fire at once, and the clock moves by FrameInterval per
// drawn frame. Only the leader timeout and the Event_Stream wait are left to
// the test: use Advance to move time.
type Headless struct {
	m     *Model
	clock time.Time
}

// NewHeadless creates a Model on a fake clock at a fixed start time and runs
// its start commands. The size is applied as a window size message.
func NewHeadless(opts Options, w, h int) *Headless {
	hl := &Headless{clock: time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)}
	opts.Now = func() time.Time { return hl.clock }
	hl.m = New(opts)
	hl.run(hl.m.start())
	hl.Send(sizeMsg(w, h))
	return hl
}

// Model returns the root model for inspection.
func (h *Headless) Model() *Model { return h.m }

// State returns the current UI state.
func (h *Headless) State() store.State { return h.m.st }

// Send implements termtest.Model.
func (h *Headless) Send(msg any) { h.run(h.m.apply(msg)) }

// View implements termtest.Model: the last drawn frame.
func (h *Headless) View() string { return h.m.frame }

// Deliver hands one Event_Stream message (api.EventMsg, api.StreamConnMsg) to
// the model, as the program does when the stream channel yields it.
func (h *Headless) Deliver(v any) { h.Send(eventIn{v: v}) }

// Advance moves the clock by d and expires the leader sequence if it is due.
func (h *Headless) Advance(d time.Duration) {
	h.clock = h.clock.Add(d)
	if h.m.mach.IsArmed() || !h.m.mach.Deadline().IsZero() {
		h.Send(leaderTick{})
	}
	if h.m.draftArmed {
		h.Send(draftTick{})
	}
}

func (h *Headless) run(cmds []command) {
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = cmds[1:]
		switch {
		case c.effect != nil:
			if run, ok := h.m.screenEffect(*c.effect); ok {
				cmds = append(cmds, h.m.apply(effectDone{msgs: run()})...)
			} else if h.m.runner != nil {
				cmds = append(cmds, h.m.apply(effectDone{msgs: h.m.runner.Run(h.m.ctx, *c.effect)})...)
			}
		case c.isTick:
			h.clock = h.clock.Add(FrameInterval)
			cmds = append(cmds, h.m.apply(frameTick{})...)
		case c.draft:
			// Fired by Advance, like the leader timeout.
		case c.edit != nil:
			cmds = append(cmds, h.m.apply(h.m.runEdit(*c.edit))...)
		case c.quit:
			h.m.quit = true
		}
	}
}

// SendAll sends the messages in order.
func (h *Headless) SendAll(msgs ...any) {
	for _, m := range msgs {
		h.Send(m)
	}
}
