package app

import (
	"os"
	"strconv"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// The tab settings of task 23.8 (Requirements 22.70 to 22.72): tui.tabs_mode,
// tui.tabs_scope and tui.tabs_indicators. The defaults (auto, directory, status)
// give the strip of task 22.2 unchanged.

// tabsMode returns the configured mode; anything but on and off is auto.
func tabsMode(p prefs.Prefs) string {
	switch v := p.String(prefs.KeyTabsMode); v {
	case prefs.TabsModeOn, prefs.TabsModeOff:
		return v
	}
	return prefs.TabsModeAuto
}

// tabsDirectoryScope reports whether the strip lists only the tabs of the
// directory of the active session.
func tabsDirectoryScope(p prefs.Prefs) bool {
	return p.String(prefs.KeyTabsScope) == prefs.TabsScopeDirectory
}

// tabsStatus reports whether the strip marks tabs with state glyphs.
func tabsStatus(p prefs.Prefs) bool {
	return p.String(prefs.KeyTabsIndicators) == prefs.TabsIndicatorStatus
}

// tabsEnough reports whether open Session_Tabs call for a strip under the
// mode: auto and on need at least one, off never shows it (Requirement 8.3).
func tabsEnough(p prefs.Prefs, open int) bool {
	switch tabsMode(p) {
	case prefs.TabsModeOff:
		return false
	case prefs.TabsModeAuto:
		if inMultiplexer() { // the multiplexer has tabs of its own
			return false
		}
	}
	return open >= 1
}

// inMultiplexer reports whether the terminal runs inside tmux, screen or zellij.
func inMultiplexer() bool {
	for _, k := range []string{"TMUX", "STY", "ZELLIJ"} {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return false
}

// scopedTabs returns the tabs the strip lists under tui.tabs_scope, with the
// index of the active one. With scope all it returns t itself.
func scopedTabs(t Tabs, st store.State) Tabs {
	if !tabsDirectoryScope(st.Prefs) || t.Active < 0 || t.Active >= len(t.Items) {
		return t
	}
	dir := tabDirectory(st, t.ActiveID())
	out := Tabs{Active: -1, Closed: t.Closed}
	for i, id := range t.Items {
		// A session whose directory is not known yet (not loaded) stays listed.
		if d := tabDirectory(st, id); i == t.Active || d == dir || d == "" || dir == "" {
			if i == t.Active {
				out.Active = len(out.Items)
			}
			out.Items = append(out.Items, id)
		}
	}
	return out
}

func tabDirectory(st store.State, id string) string {
	if ss := st.Sessions[id]; ss != nil {
		return ss.Meta.Directory
	}
	return ""
}

// scopedSlot returns the session id of tab number n among the tabs the strip
// shows (Requirement 22.71).
func (m *Model) scopedSlot(n int) (string, bool) {
	return scopedTabs(m.tabs, m.st).Slot(n)
}

// tabBusy reports whether the session is working.
func tabBusy(st store.State, id string) bool {
	if ss := st.Sessions[id]; ss != nil && ss.Status == store.AgentBusy {
		return true
	}
	for _, s := range st.SessionList {
		if s.ID == id {
			return s.Busy
		}
	}
	return false
}

// tabGlyph is the state glyph of a tab under tui.tabs_indicators status: the
// spinner frame for a busy session, `!` in error for an error mark, `•` in
// primary for an activity mark and `○` in text-weak otherwise (Requirement
// 22.72).
func tabGlyph(st store.State, id string) string {
	switch {
	case tabBusy(st, id):
		return PaintIn(st.Theme.Colors, "primary", render.SpinnerFrame(time.Duration(time.Now().UnixNano())))
	case st.TabNav.Kind(id) == store.UnreadError:
		return PaintIn(st.Theme.Colors, "error", "!")
	case st.TabNav.Kind(id) == store.UnreadActivity:
		return PaintIn(st.Theme.Colors, "primary", "•")
	}
	return PaintIn(st.Theme.Colors, "text-weak", "○")
}

// tabHead is what precedes a tab label: the Unread_Mark and number, or the
// state glyph under status indicators.
func tabHead(st store.State, id string, i int) string {
	if tabsStatus(st.Prefs) {
		return tabGlyph(st, id)
	}
	return tabMark(st, id) + strconv.Itoa(i+1)
}
