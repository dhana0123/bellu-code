package dialogs

import (
	"sync"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
)

// PinStore holds the pinned session ids (Requirement 21.60). *statefiles.Pins
// implements it.
type PinStore interface {
	// List returns the pinned ids in the order they were pinned.
	List() []string
	// Toggle flips the pin of id and reports whether it is pinned afterwards.
	Toggle(id string) bool
	// Prune drops the pins for which exists is false and reports a change.
	Prune(exists func(id string) bool) bool
}

var _ PinStore = (*statefiles.Pins)(nil)

var pinSrc struct {
	mu sync.Mutex
	s  PinStore
}

// SetPinStore sets the pins the session list and the sidebar use. The launcher
// passes the pins of its state files (statefiles.Store.Pins). Without a call
// the pins live in pins.json of the default data directory; under go test they
// stay in memory.
func SetPinStore(s PinStore) {
	pinSrc.mu.Lock()
	defer pinSrc.mu.Unlock()
	pinSrc.s = s
}

// Pins returns the pin store in use.
func Pins() PinStore {
	pinSrc.mu.Lock()
	defer pinSrc.mu.Unlock()
	if pinSrc.s == nil {
		dir := statefiles.DefaultDataDir()
		if dir == "" || testing.Testing() {
			pinSrc.s = statefiles.NewMemoryPins()
		} else {
			pinSrc.s = statefiles.OpenPins(dir, nil)
		}
	}
	return pinSrc.s
}

// PinMark is shown next to a pinned session in the session list and the sidebar.
const PinMark = "◆"

// PinnedHeading is the heading of the pinned sessions in the session list.
const PinnedHeading = "Pinned"

// PinnedFirst orders ids so that the pinned ones come first, in pin order, and
// the others follow in their given order. Pins for ids that are not in ids are
// ignored.
func PinnedFirst(ids, pinned []string) []string {
	present := make(map[string]bool, len(ids))
	for _, id := range ids {
		present[id] = true
	}
	out := make([]string, 0, len(ids))
	done := map[string]bool{}
	for _, p := range pinned {
		if present[p] && !done[p] {
			done[p] = true
			out = append(out, p)
		}
	}
	for _, id := range ids {
		if !done[id] {
			out = append(out, id)
		}
	}
	return out
}

// KeyPinSession is the key that toggles the pin of the session under the cursor
// in the session list.
const KeyPinSession = "ctrl+o"
