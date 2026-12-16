package config

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// ReloadDebounce is how long the watcher waits after the last file change
// before it reloads (Requirement 6.9).
const ReloadDebounce = 250 * time.Millisecond

// Publisher receives Event_Stream messages. *event.Bus satisfies it.
type Publisher interface {
	Publish(typ string, data json.RawMessage) event.Event
}

// ErrorPayload is one entry of the config.invalid event.
type ErrorPayload struct {
	Source string `json:"source"`
	Line   int    `json:"line,omitempty"`
	Col    int    `json:"col,omitempty"`
	Path   string `json:"path,omitempty"`
	Reason string `json:"reason"`
}

// InvalidPayload is the data of a config.invalid event.
type InvalidPayload struct {
	Errors []ErrorPayload `json:"errors"`
}

// UpdatedPayload is the data of a config.updated event.
type UpdatedPayload struct {
	Sources []string `json:"sources"`
}

// Watcher reloads the config when a config file or folder changes.
type Watcher struct {
	opts     Options
	snap     *Snapshot
	pub      Publisher
	debounce time.Duration

	mu   sync.Mutex
	subs []func(*Resolved)

	fs     *fsnotify.Watcher
	files  map[string]bool // config file paths, cleaned
	dirs   []string        // folders to watch, lowest precedence first
	cancel context.CancelFunc
	done   chan struct{}
}

// NewWatcher watches the global folder, the project folder and
// <project>/.bellu/ for opts. Call Start to begin and Close to stop. pub may
// be nil.
func NewWatcher(opts Options, snap *Snapshot, pub Publisher) *Watcher {
	w := &Watcher{opts: opts, snap: snap, pub: pub, debounce: ReloadDebounce, files: map[string]bool{}}
	seen := map[string]bool{}
	for _, p := range FilePaths(opts) {
		p = filepath.Clean(p)
		w.files[p] = true
		if d := filepath.Dir(p); !seen[d] {
			seen[d] = true
			w.dirs = append(w.dirs, d)
		}
	}
	return w
}

// Subscribe registers fn to run, in registration order, after each successful
// reload and after the new snapshot is stored.
func (w *Watcher) Subscribe(fn func(*Resolved)) {
	w.mu.Lock()
	w.subs = append(w.subs, fn)
	w.mu.Unlock()
}

// Start begins watching. The watches are in place when Start returns, so a
// write made afterwards is seen.
func (w *Watcher) Start(ctx context.Context) error {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	w.fs = fw
	w.syncWatches()
	ctx, w.cancel = context.WithCancel(ctx)
	w.done = make(chan struct{})
	go w.run(ctx)
	return nil
}

// Close stops the watcher and waits for the loop to exit.
func (w *Watcher) Close() error {
	if w.cancel == nil {
		return nil
	}
	w.cancel()
	<-w.done
	w.cancel = nil
	return w.fs.Close()
}

// syncWatches watches each config folder, or its nearest existing ancestor
// when the folder is missing, so creating it later is still seen. It runs
// again after every folder-level event.
func (w *Watcher) syncWatches() {
	for _, d := range w.dirs {
		for p := d; ; p = filepath.Dir(p) {
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				_ = w.fs.Add(p) // adding twice is harmless
				break
			}
			if filepath.Dir(p) == p {
				break
			}
		}
	}
}

// relevant reports whether an event could change the resolved config: a
// config file, or a config folder appearing or disappearing.
func (w *Watcher) relevant(name string) bool {
	name = filepath.Clean(name)
	if w.files[name] {
		return true
	}
	for _, d := range w.dirs {
		if d == name {
			return true
		}
	}
	return false
}

func (w *Watcher) run(ctx context.Context) {
	defer close(w.done)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	pending := false
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.fs.Events:
			if !ok {
				return
			}
			if ev.Op&fsnotify.Chmod == ev.Op || !w.relevant(ev.Name) {
				// A missing folder is watched through an ancestor; any create
				// there may be the folder, so refresh the watch set.
				if ev.Op.Has(fsnotify.Create) {
					w.syncWatches()
				}
				continue
			}
			w.syncWatches()
			if pending && !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(w.debounce)
			pending = true
		case <-timer.C:
			pending = false
			w.Reload()
		case _, ok := <-w.fs.Errors:
			if !ok {
				return
			}
		}
	}
}

// Reload loads every source in precedence order. On success it swaps the
// snapshot, notifies subscribers and publishes one config.updated. On failure
// the old snapshot stays and one config.invalid carries the errors.
func (w *Watcher) Reload() error {
	res, err := Load(w.opts)
	if err != nil {
		w.publish(event.TypeConfigInvalid, InvalidPayload{Errors: errorPayloads(err)})
		return err
	}
	w.snap.Store(res)
	w.mu.Lock()
	subs := append([]func(*Resolved){}, w.subs...)
	w.mu.Unlock()
	for _, fn := range subs {
		fn(res)
	}
	w.publish(event.TypeConfigUpdated, UpdatedPayload{Sources: res.Sources})
	return nil
}

func (w *Watcher) publish(typ string, v any) {
	if w.pub == nil {
		return
	}
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	w.pub.Publish(typ, b)
}

func errorPayloads(err error) []ErrorPayload {
	out := []ErrorPayload{}
	for _, pe := range ParseErrors(err) {
		out = append(out, ErrorPayload{Source: pe.Source, Line: pe.Line, Col: pe.Col, Path: pe.Path, Reason: pe.Reason})
	}
	if len(out) == 0 {
		// Not a parse fault (for example an unreadable file).
		out = append(out, ErrorPayload{Reason: err.Error()})
	}
	return out
}
