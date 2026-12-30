package statefiles

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

const filePins = "pins.json"

// Pins holds the ids of the pinned sessions in the order they were pinned
// (Requirement 21.60). The Core has no pin field on a session, so the pins stay
// in the file pins.json of the TUI data directory. It is safe for concurrent
// use and keeps running from memory when the file cannot be written.
type Pins struct {
	dir    string
	notice func(string)
	once   sync.Once

	mu  sync.Mutex
	ids []string
}

// OpenPins loads <dataDir>/tui/pins.json. A missing file is not an error; an
// unreadable or unparsable one starts empty and calls notice once.
func OpenPins(dataDir string, notice func(string)) *Pins {
	p := &Pins{dir: filepath.Join(dataDir, "tui"), notice: notice}
	b, err := os.ReadFile(filepath.Join(p.dir, filePins))
	switch {
	case err == nil:
		var ids []string
		if json.Unmarshal(b, &ids) != nil {
			p.fallback()
		} else {
			p.ids = dedupe(ids)
		}
	case !errors.Is(err, fs.ErrNotExist):
		p.fallback()
	}
	return p
}

// NewMemoryPins returns pins that never touch the disk.
func NewMemoryPins() *Pins { return &Pins{} }

// DefaultDataDir returns ~/.local/share/bellu, the data directory of the Core
// and the TUI, or "" when the home directory is unknown.
func DefaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "bellu")
}

var pinsByStore sync.Map // *Store -> *Pins

// Pins returns the pins that live next to the other state files of s. The same
// value is returned on every call.
func (s *Store) Pins() *Pins {
	if v, ok := pinsByStore.Load(s); ok {
		return v.(*Pins)
	}
	var p *Pins
	if s.dir == "" {
		p = NewMemoryPins()
	} else {
		p = OpenPins(filepath.Dir(s.dir), s.notice)
	}
	v, _ := pinsByStore.LoadOrStore(s, p)
	return v.(*Pins)
}

func (p *Pins) fallback() {
	p.once.Do(func() {
		if p.notice != nil {
			p.notice(UnavailableNotice)
		}
	})
}

func dedupe(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// save writes the ids atomically. The caller holds p.mu.
func (p *Pins) save() {
	if p.dir == "" {
		return
	}
	ids := p.ids
	if ids == nil {
		ids = []string{}
	}
	b, err := json.Marshal(ids)
	if err == nil {
		err = writeAtomic(p.dir, filePins, b)
	}
	if err != nil {
		p.fallback()
	}
}

// List returns the pinned ids in the order they were pinned.
func (p *Pins) List() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.ids...)
}

// Has reports whether id is pinned.
func (p *Pins) Has(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, x := range p.ids {
		if x == id {
			return true
		}
	}
	return false
}

// Toggle pins id when it is not pinned, and unpins it otherwise. It returns
// whether id is pinned afterwards. A new pin goes last.
func (p *Pins) Toggle(id string) bool {
	if id == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, x := range p.ids {
		if x == id {
			p.ids = append(append([]string(nil), p.ids[:i]...), p.ids[i+1:]...)
			p.save()
			return false
		}
	}
	p.ids = append(append([]string(nil), p.ids...), id)
	p.save()
	return true
}

// Prune drops every pin for which exists reports false (a session that no
// longer exists, Requirement 21.61). It reports whether a pin was dropped.
func (p *Pins) Prune(exists func(id string) bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := make([]string, 0, len(p.ids))
	for _, x := range p.ids {
		if exists(x) {
			kept = append(kept, x)
		}
	}
	if len(kept) == len(p.ids) {
		return false
	}
	p.ids = kept
	p.save()
	return true
}
