package statefiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

var namedRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Named is one JSON state file of the TUI data directory that has no typed
// accessor in Store, such as layout.json or frecency.json. Writes are atomic
// (writeAtomic). The last saved value is always kept in memory, so a directory
// that cannot be written leaves the value readable for this run; the store then
// shows its unavailable notice once. It is safe for concurrent use.
type Named struct {
	s    *Store
	file string

	mu  sync.Mutex
	mem []byte // last saved or loaded JSON, nil when none
}

// Named returns the state file name+".json". The same *Named comes back for the
// same name. The name must be lowercase letters, digits, '-' and '_' and
// start with a letter or digit, so it can never leave the data directory; any
// other name panics, as it is a programming error. A store without a directory
// (NewMemory) keeps the value in memory only.
func (s *Store) Named(name string) *Named {
	if !namedRE.MatchString(name) {
		panic(fmt.Sprintf("statefiles: Named: invalid name %q", name))
	}
	s.namedMu.Lock()
	defer s.namedMu.Unlock()
	if n, ok := s.named[name]; ok {
		return n
	}
	if s.named == nil {
		s.named = map[string]*Named{}
	}
	n := &Named{s: s, file: name + ".json"}
	s.named[name] = n
	return n
}

// Path returns the file path, "" when the store has no directory.
func (n *Named) Path() string {
	if n.s.dir == "" {
		return ""
	}
	return filepath.Join(n.s.dir, n.file)
}

// Load decodes the saved value into v (a pointer) and reports whether there was
// one. The value saved in this run wins over the file. A missing file gives
// false. An unreadable or unparsable file gives false and the store's notice;
// v is then left as it was.
func (n *Named) Load(v any) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	b := n.mem
	if b == nil && n.s.dir != "" {
		raw, err := os.ReadFile(n.Path())
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				n.s.fallback()
			}
			return false
		}
		b = raw
	}
	if b == nil {
		return false
	}
	if err := json.Unmarshal(b, v); err != nil {
		n.s.fallback()
		return false
	}
	n.mem = b
	return true
}

// Save encodes v and writes it atomically. The value stays in memory even when
// the write fails; a write failure calls the store's notice once and is not an
// error. Save returns an error only when v cannot be encoded.
func (n *Named) Save(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.mem = b
	if n.s.dir == "" {
		return nil
	}
	if err := writeAtomic(n.s.dir, n.file, b); err != nil {
		n.s.fallback()
	}
	return nil
}
