package session

import (
	"sort"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/app"
)

// SidebarSection draws one extra section of the sidebar for a session. It
// returns the whole section, title line first, as plain lines; nothing hides
// the section. The root truncates each line to w and adds a blank line before
// the section.
type SidebarSection func(env app.Env, sessionID string, w int) []string

type sidebarEntry struct {
	name     string
	priority int
	fn       SidebarSection
}

var sidebarSections = struct {
	mu   sync.RWMutex
	list []sidebarEntry // sorted by priority, then name
}{}

// AddSidebarSection registers a sidebar section. The sections follow the
// built-in ones (sessions, context, changed files, todos) in order of
// priority, then name. It panics on an empty or duplicate name or a nil
// function. Call it from an init function.
func AddSidebarSection(name string, priority int, fn SidebarSection) {
	if strings.TrimSpace(name) == "" || fn == nil {
		panic("session: AddSidebarSection: needs a name and a function")
	}
	sidebarSections.mu.Lock()
	defer sidebarSections.mu.Unlock()
	for _, e := range sidebarSections.list {
		if e.name == name {
			panic("session: AddSidebarSection: duplicate section " + name)
		}
	}
	sidebarSections.list = append(sidebarSections.list, sidebarEntry{name, priority, fn})
	sort.SliceStable(sidebarSections.list, func(i, j int) bool {
		a, b := sidebarSections.list[i], sidebarSections.list[j]
		if a.priority != b.priority {
			return a.priority < b.priority
		}
		return a.name < b.name
	})
}

// extraSidebarLines returns the lines of the registered sections, each after a
// blank line; nil when none is registered or all are empty.
func extraSidebarLines(env app.Env, id string, w int) []string {
	sidebarSections.mu.RLock()
	list := sidebarSections.list
	sidebarSections.mu.RUnlock()
	var out []string
	for _, e := range list {
		if sec := e.fn(env, id, w); len(sec) > 0 {
			out = append(out, "")
			noteSidebarSection(e.name, len(out)) // for the click of a row
			out = append(out, sec...)
		}
	}
	return out
}
