// Package statefiles stores the TUI state files (prompt history, favorites
// cache, draft text, sidebar state) in the "tui" directory under the Bellu Code
// data directory. The data directory path is injected by the caller.
//
// Writes go to a temporary file in the same directory and are renamed over the
// target. State is always kept in memory. When the directory cannot be read or
// written, the store keeps running from memory and calls the notice function
// exactly once.
package statefiles

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// HistoryLimit is the number of prompts kept per project.
const HistoryLimit = 100

// UnavailableNotice is the single notice shown when the state files cannot be used.
const UnavailableNotice = "State files are unavailable; history, favorites, drafts and sidebar state are kept in memory for this session."

const (
	fileHistory     = "history.json"
	fileFavorites   = "favorites.json"
	fileDrafts      = "drafts.json"
	fileSidebar     = "sidebar.json"
	fileSidebarHide = "sidebar-hidden.json"
)

// Store holds the state files. It is safe for concurrent use.
type Store struct {
	dir    string
	notice func(string)

	mu            sync.Mutex
	once          sync.Once
	history       map[string][]string
	favorites     []string
	drafts        map[string]string
	sidebar       bool
	sidebarHidden bool
	stash         []StashEntry

	namedMu sync.Mutex
	named   map[string]*Named // state files made by Named, see named.go
}

// Open loads the state from <dataDir>/tui. notice may be nil. A missing file is
// not an error; an unreadable or unparsable file triggers the fallback notice.
func Open(dataDir string, notice func(string)) *Store {
	s := &Store{
		dir:     filepath.Join(dataDir, "tui"),
		notice:  notice,
		history: map[string][]string{},
		drafts:  map[string]string{},
	}
	s.load(fileHistory, &s.history)
	s.load(fileFavorites, &s.favorites)
	s.load(fileDrafts, &s.drafts)
	s.load(fileSidebar, &s.sidebar)
	s.load(fileSidebarHide, &s.sidebarHidden)
	s.load(fileStash, &s.stash)
	if len(s.stash) > StashLimit {
		s.stash = s.stash[:StashLimit]
	}
	if s.history == nil {
		s.history = map[string][]string{}
	}
	if s.drafts == nil {
		s.drafts = map[string]string{}
	}
	return s
}

// NewMemory returns a store that never touches the disk and shows no notice.
func NewMemory() *Store {
	return &Store{history: map[string][]string{}, drafts: map[string]string{}}
}

func (s *Store) load(name string, v any) {
	if s.dir == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.fallback()
		}
		return
	}
	if err := json.Unmarshal(b, v); err != nil {
		s.fallback()
	}
}

func (s *Store) fallback() {
	s.once.Do(func() {
		if s.notice != nil {
			s.notice(UnavailableNotice)
		}
	})
}

// save writes v atomically (temp file plus rename). Must hold s.mu or be in Open.
func (s *Store) save(name string, v any) {
	if s.dir == "" {
		return
	}
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	if err := writeAtomic(s.dir, name, b); err != nil {
		s.fallback()
	}
}

func writeAtomic(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// History returns a copy of the prompt history of a project, oldest first.
func (s *Store) History(project string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.history[project]...)
}

// AddHistory appends a prompt to a project's history, keeping the newest
// HistoryLimit entries. Empty prompts and repeats of the last entry are skipped.
func (s *Store) AddHistory(project, prompt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.history[project]
	if prompt == "" || (len(h) > 0 && h[len(h)-1] == prompt) {
		return
	}
	h = append(h, prompt)
	if len(h) > HistoryLimit {
		h = append([]string(nil), h[len(h)-HistoryLimit:]...)
	}
	s.history[project] = h
	s.save(fileHistory, s.history)
}

// Favorites returns a copy of the cached favorite model ids.
func (s *Store) Favorites() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.favorites...)
}

// SetFavorites replaces the cached favorite model ids.
func (s *Store) SetFavorites(ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.favorites = append([]string(nil), ids...)
	s.save(fileFavorites, s.favorites)
}

// Draft returns the saved draft text of a session.
func (s *Store) Draft(sessionID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drafts[sessionID]
}

// SetDraft saves the draft text of a session. Empty text removes the draft.
func (s *Store) SetDraft(sessionID, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if text == "" {
		if _, ok := s.drafts[sessionID]; !ok {
			return
		}
		delete(s.drafts, sessionID)
	} else {
		s.drafts[sessionID] = text
	}
	s.save(fileDrafts, s.drafts)
}

// SidebarVisible returns the saved sidebar toggle state.
func (s *Store) SidebarVisible() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sidebar
}

// SetSidebarVisible saves the sidebar toggle state.
func (s *Store) SetSidebarVisible(v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sidebar = v
	s.save(fileSidebar, s.sidebar)
}

// SidebarHidden reports whether the user hid the sidebar that is docked on a
// wide screen. The default is false: the sidebar is shown.
func (s *Store) SidebarHidden() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sidebarHidden
}

// SetSidebarHidden saves whether the user hid the docked sidebar.
func (s *Store) SetSidebarHidden(v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sidebarHidden = v
	s.save(fileSidebarHide, s.sidebarHidden)
}
