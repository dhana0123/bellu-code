package hook

import (
	"context"
	"fmt"
	"log"
	"sync"
)

// Runner holds the handlers of every point. The zero value is ready to use;
// a nil *Runner fires nothing.
type Runner struct {
	// Logger receives handler errors and panics of the points that do not
	// fail; nil uses log.Printf.
	Logger func(format string, args ...any)

	mu       sync.RWMutex
	next     int
	handlers map[Point][]entry
}

type entry struct {
	id int
	h  Handler
}

// Register adds h at point p, after the handlers already there. It is meant
// for wiring time (cmd/bellu/serve.go). The returned function removes h.
func (r *Runner) Register(p Point, h Handler) (unregister func()) {
	if h == nil {
		return func() {}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.handlers == nil {
		r.handlers = map[Point][]entry{}
	}
	r.next++
	id := r.next
	r.handlers[p] = append(r.handlers[p], entry{id: id, h: h})
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		hs := r.handlers[p]
		for i, e := range hs {
			if e.id == id {
				r.handlers[p] = append(hs[:i:i], hs[i+1:]...)
				return
			}
		}
	}
}

// Has reports whether point p has a handler.
func (r *Runner) Has(p Point) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.handlers[p]) > 0
}

// Fire calls the handlers of ev.Point in registration order. At tool.before
// the first error (a panic counts as one) stops the handlers and is
// returned. At every other point errors and panics are logged, the next
// handler runs and Fire returns nil.
func (r *Runner) Fire(ctx context.Context, ev *Event) error {
	if r == nil || ev == nil {
		return nil
	}
	r.mu.RLock()
	hs := append([]entry(nil), r.handlers[ev.Point]...)
	r.mu.RUnlock()
	for _, e := range hs {
		err := call(ctx, e.h, ev)
		if err == nil {
			continue
		}
		if ev.Point == ToolBefore {
			return err
		}
		r.Logf("hook %s: %v", ev.Point, err)
	}
	return nil
}

// call runs one handler and turns a panic into an error.
func call(ctx context.Context, h Handler, ev *Event) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("handler panicked: %v", p)
		}
	}()
	return h(ctx, ev)
}

// Logf writes a line to the runner's logger. It is safe on a nil Runner.
func (r *Runner) Logf(format string, args ...any) {
	if r != nil && r.Logger != nil {
		r.Logger(format, args...)
		return
	}
	log.Printf(format, args...)
}
