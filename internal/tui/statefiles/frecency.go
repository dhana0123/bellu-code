package statefiles

import (
	"sort"
	"sync"
)

// MaxFrecencyEntries is the most entries frecency.json keeps.
const MaxFrecencyEntries = 1000

// FrecencyEntry is the use record of one absolute path.
type FrecencyEntry struct {
	Path      string  `json:"path"`
	Frequency float64 `json:"frequency"`
	LastOpen  int64   `json:"lastOpen"` // Unix milliseconds
}

// TouchFrecency returns entries with path counted once more and last used at
// nowMs. The result is newest first and holds at most MaxFrecencyEntries; the
// input slice is not changed.
func TouchFrecency(entries []FrecencyEntry, path string, nowMs int64) []FrecencyEntry {
	out := make([]FrecencyEntry, 0, len(entries)+1)
	freq := 0.0
	for _, e := range entries {
		if e.Path == path {
			freq = e.Frequency
			continue
		}
		out = append(out, e)
	}
	out = append(out, FrecencyEntry{Path: path, Frequency: freq + 1, LastOpen: nowMs})
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastOpen > out[j].LastOpen })
	if len(out) > MaxFrecencyEntries {
		out = out[:MaxFrecencyEntries]
	}
	return out
}

// Frecency is the frecency.json state file (Requirement 22.73): the use count
// and last use time of the files the user accepted or opened. It is safe for
// concurrent use and keeps running from memory when the file cannot be written.
type Frecency struct {
	n      *Named
	mu     sync.Mutex
	loaded bool
	list   []FrecencyEntry
	by     map[string]FrecencyEntry
}

var (
	frecMu sync.Mutex
	frecBy = map[*Named]*Frecency{}
)

// Frecency returns the frecency state file of the store; the same value comes
// back for the same store.
func (s *Store) Frecency() *Frecency {
	n := s.Named("frecency")
	frecMu.Lock()
	defer frecMu.Unlock()
	if f, ok := frecBy[n]; ok {
		return f
	}
	f := &Frecency{n: n}
	frecBy[n] = f
	return f
}

func (f *Frecency) load() {
	if f.loaded {
		return
	}
	f.loaded = true
	var l []FrecencyEntry
	f.n.Load(&l)
	if len(l) > MaxFrecencyEntries {
		sort.SliceStable(l, func(i, j int) bool { return l[i].LastOpen > l[j].LastOpen })
		l = l[:MaxFrecencyEntries]
	}
	f.set(l)
}

func (f *Frecency) set(l []FrecencyEntry) {
	f.list = l
	f.by = make(map[string]FrecencyEntry, len(l))
	for _, e := range l {
		f.by[e.Path] = e
	}
}

// Entries returns a copy of the entries, newest first.
func (f *Frecency) Entries() []FrecencyEntry {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.load()
	return append([]FrecencyEntry(nil), f.list...)
}

// Get returns the entry of an absolute path.
func (f *Frecency) Get(path string) (FrecencyEntry, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.load()
	e, ok := f.by[path]
	return e, ok
}

// Record counts one use of the absolute path at nowMs and saves the file.
func (f *Frecency) Record(path string, nowMs int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.load()
	l := TouchFrecency(f.list, path, nowMs)
	f.set(l)
	_ = f.n.Save(l)
}
