package app

import "time"

// FrameInterval is the minimum time between two rendered frames (at most 60 in any closed 1 s window; 16 ms would allow 63).
const FrameInterval = 17 * time.Millisecond

// LivenessInterval is the period of the only timer that runs while the UI is idle.
const LivenessInterval = 30 * time.Second

// Coalescer decides when a frame may be drawn. It owns no timers and reads no clock:
// the caller passes the current time and schedules the returned delay, so tests can
// inject time. A tick is requested only while the state is dirty; an idle UI asks for none.
type Coalescer struct {
	interval time.Duration
	dirty    bool
	armed    bool
	hasDrawn bool
	last     time.Time
}

// NewCoalescer returns a Coalescer; a non-positive interval selects FrameInterval.
func NewCoalescer(interval time.Duration) *Coalescer {
	if interval <= 0 {
		interval = FrameInterval
	}
	return &Coalescer{interval: interval}
}

// MarkDirty records that state changed. When it returns arm=true the caller must
// schedule exactly one tick after delay; otherwise a tick is already pending.
func (c *Coalescer) MarkDirty(now time.Time) (arm bool, delay time.Duration) {
	c.dirty = true
	if c.armed {
		return false, 0
	}
	c.armed = true
	if !c.hasDrawn {
		return true, 0
	}
	if wait := c.interval - now.Sub(c.last); wait > 0 {
		return true, wait
	}
	return true, 0
}

// Tick handles the scheduled tick. render=true means draw one frame now. The pending
// tick is consumed; the next MarkDirty arms a new one, so nothing runs while idle.
func (c *Coalescer) Tick(now time.Time) (render bool) {
	c.armed = false
	if !c.dirty {
		return false
	}
	c.dirty = false
	c.hasDrawn = true
	c.last = now
	return true
}

// Dirty reports whether a frame is waiting to be drawn.
func (c *Coalescer) Dirty() bool { return c.dirty }

// Liveness tracks the idle liveness check without a timer of its own.
type Liveness struct {
	interval time.Duration
	last     time.Time
}

// NewLiveness starts the liveness clock at now; a non-positive interval selects LivenessInterval.
func NewLiveness(now time.Time, interval time.Duration) *Liveness {
	if interval <= 0 {
		interval = LivenessInterval
	}
	return &Liveness{interval: interval, last: now}
}

// Next returns the time of the next check.
func (l *Liveness) Next() time.Time { return l.last.Add(l.interval) }

// Due reports whether a check is due at now, and if so restarts the period.
func (l *Liveness) Due(now time.Time) bool {
	if now.Before(l.Next()) {
		return false
	}
	l.last = now
	return true
}
