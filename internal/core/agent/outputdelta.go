package agent

import (
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// outputDeltaInterval is the least time between two tool.output.delta events
// of one part.
const outputDeltaInterval = 50 * time.Millisecond

// outputDeltaKey is the Call.Progress metadata key under which a tool (the
// shell) hands over a chunk of live output. The turn consumes it: it is
// published as tool.output.delta and never stored in the part metadata.
const outputDeltaKey = tool.ProgressOutputDelta

// deltaCoalescer batches chunks of live output into at most one publish per
// interval. The first chunk after a quiet period goes out at once; chunks
// that arrive inside the interval are joined and sent when it ends, or by
// Close when the command ends.
type deltaCoalescer struct {
	interval time.Duration
	publish  func(delta string)

	mu     sync.Mutex
	buf    []byte
	last   time.Time
	timer  *time.Timer
	closed bool
}

func newDeltaCoalescer(interval time.Duration, publish func(string)) *deltaCoalescer {
	return &deltaCoalescer{interval: interval, publish: publish}
}

// Add queues a chunk.
func (c *deltaCoalescer) Add(s string) {
	if s == "" {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.buf = append(c.buf, s...)
	wait := c.interval - time.Since(c.last)
	if wait <= 0 {
		out := c.takeLocked()
		c.mu.Unlock()
		c.publish(out)
		return
	}
	if c.timer == nil {
		c.timer = time.AfterFunc(wait, c.fire)
	}
	c.mu.Unlock()
}

func (c *deltaCoalescer) fire() {
	c.mu.Lock()
	c.timer = nil
	if c.closed || len(c.buf) == 0 {
		c.mu.Unlock()
		return
	}
	out := c.takeLocked()
	c.mu.Unlock()
	c.publish(out)
}

func (c *deltaCoalescer) takeLocked() string {
	out := string(c.buf)
	c.buf, c.last = nil, time.Now()
	return out
}

// Close publishes what is left and stops the coalescer.
func (c *deltaCoalescer) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	out := string(c.buf)
	c.buf = nil
	c.mu.Unlock()
	if out != "" {
		c.publish(out)
	}
}
