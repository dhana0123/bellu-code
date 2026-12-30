package app

import (
	"context"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// DocsURL is the Bellu Code documentation page that the open-documentation
// command opens. It is configurable: the BELLU_DOCS_URL environment variable
// overrides it (Requirement 20.45).
const DocsURL = "https://belluai.com/docs"

// DocsURLEnv names the environment variable that overrides DocsURL.
const DocsURLEnv = "BELLU_DOCS_URL"

// Effect kinds of the shell commands. RegisterShellEffects and
// RegisterExtendedDialogs provide their runners.
const (
	EffOpenURL   store.EffectKind = "open_url"   // url
	EffStashPush store.EffectKind = "stash_push" // text
	EffStashPop  store.EffectKind = "stash_pop"
)

// StashPushed reports the result of the stash push effect. OK is false when
// the entry was not saved.
type StashPushed struct {
	Text string
	OK   bool
}

// StashPopped reports the result of the stash pop effect: the newest entry,
// removed from the stash, or OK false when the stash is empty or unavailable.
type StashPopped struct {
	Text string
	OK   bool
}

// ---- terminal title (Requirements 20.41, 20.42) ----

// desiredTitle is the terminal title for the current route.
func (m *Model) desiredTitle() string {
	t := term.Title("")
	if m.st.Route.Kind == store.RouteSession {
		t = term.Title(tabLabel(m.st, m.st.Route.SessionID))
	}
	if store.AttentionPending(m.st) {
		t = term.AttentionTitle(t) // Requirement 21.156
	}
	return t
}

// Title returns the terminal title last set, "" when none was set.
func (m *Model) Title() string { return m.title }

// TitlePushed reports whether the TUI saved the title the terminal had at
// launch, so the launcher must restore it with term.PopTitleSeq on exit.
func (m *Model) TitlePushed() bool { return m.titlePushed }

// titleCommands returns the commands that bring the terminal title up to date.
func (m *Model) titleCommands() []command {
	if !m.st.Prefs.TerminalTitle {
		return nil
	}
	want := m.desiredTitle()
	if want == m.title && m.titlePushed {
		return nil
	}
	seq := term.SetTitleSeq(want)
	if !m.titlePushed {
		seq = term.PushTitleSeq + seq
		m.titlePushed = true
	}
	m.title = want
	return []command{{raw: seq}}
}

// restoreTitle returns the commands that give the terminal its launch title.
func (m *Model) restoreTitle() []command {
	if !m.titlePushed {
		return nil
	}
	m.titlePushed, m.title = false, ""
	return []command{{raw: term.PopTitleSeq}}
}

// ---- tabs (Requirements 20.35 to 20.40) ----

// Tabs returns the open Session_Tabs.
func (m *Model) Tabs() Tabs { return m.tabs }

func (m *Model) tabStripShown() bool {
	return m.st.Route.Kind == store.RouteSession && tabsEnough(m.st.Prefs, len(m.tabs.Items)) && m.tabsAtTop() && !m.fullBody()
}

// tabStripH is the number of rows the Session_Tab strip takes in a route area
// h rows tall: the tabs, the underline and a blank margin row, or the tabs
// alone on a short screen. It is 0 while the strip is hidden.
func (m *Model) tabStripH(h int) int {
	switch {
	case !m.tabStripShown() || h <= 1:
		return 0
	case h >= 12:
		return 3
	}
	return 1
}

// stripH is tabStripH for the route area of lay.
func (m *Model) stripH(lay Layout) int {
	_, in := m.placeStrips(lay.Body.W, lay.Body.H)
	return m.tabStripH(in.H)
}

// tabUnderline is the row under the tabs: a weak rule with the active tab
// underlined in the primary color.
func (m *Model) tabUnderline(w int) string {
	_, spans := TabStripSpans(m.tabs, m.st, w)
	active := scopedTabs(m.tabs, m.st).Active
	th := m.st.Theme.Colors
	var b strings.Builder
	x := 0
	for _, sp := range spans {
		if sp.Index != active {
			continue
		}
		b.WriteString(PaintIn(th, "border-weak-base", strings.Repeat("─", max(sp.X0, 0))))
		b.WriteString(PaintIn(th, "primary", strings.Repeat("━", max(sp.X1-sp.X0, 0))))
		x = sp.X1
	}
	b.WriteString(PaintIn(th, "border-weak-base", strings.Repeat("─", max(w-x, 0))))
	return b.String()
}

func (m *Model) openTab(q *queue, id string) {
	m.navigate(q, store.Route{Kind: store.RouteSession, SessionID: id})
}

func (m *Model) tabAction(q *queue, a keys.Action) bool {
	if n, ok := tabSlot(string(a)); ok {
		if id, found := m.scopedSlot(n); found {
			m.tabs.Activate(m.tabs.index(id) + 1)
			m.openTab(q, id)
		} else {
			m.toast(q, store.ToastInfo, "No tab "+strconv.Itoa(n)+" is open.")
		}
		return true
	}
	switch a {
	case keys.ActTabNext, keys.ActTabPrev:
		d := 1
		if a == keys.ActTabPrev {
			d = -1
		}
		if m.tabs.Step(d) {
			m.openTab(q, m.tabs.ActiveID())
		} else {
			m.toast(q, store.ToastInfo, "No tabs are open.")
		}
	case keys.ActTabClose:
		if _, ok := m.tabs.Close(); !ok {
			m.toast(q, store.ToastInfo, "No tab is open.")
		} else if id := m.tabs.ActiveID(); id != "" {
			m.openTab(q, id)
		} else {
			m.navigate(q, store.Route{Kind: store.RouteHome})
		}
	case keys.ActTabReopen:
		if id, ok := m.tabs.Reopen(); ok {
			m.openTab(q, id)
		} else {
			m.toast(q, store.ToastInfo, "No closed tab to reopen.")
		}
	default:
		return false
	}
	return true
}

// ---- shell commands ----

// shellAction runs the actions that need the terminal or the preferences. It
// reports whether a was one of them.
func (m *Model) shellAction(q *queue, a keys.Action) bool {
	if m.tabAction(q, a) {
		return true
	}
	switch a {
	case keys.ActFavoriteNext:
		m.cycleFavorite(q, 1)
	case keys.ActFavoritePrev:
		m.cycleFavorite(q, -1)
	case keys.ActThemeModeToggle:
		m.toggleThemeMode(q)
	case keys.ActTitleToggle:
		m.toggleTitle(q)
	case keys.ActSuspend:
		m.suspend(q)
	case keys.ActOpenDocs:
		m.openDocs(q)
	case keys.ActStashPush:
		m.stashPush(q)
	case keys.ActStashPop:
		m.stashPop(q)
	case keys.ActSearch:
		m.openDialog(q, store.DialogState{Kind: DialogPalette})
	case keys.ActWhichKeyToggle:
		m.mach.ToggleWhichKey()
	case keys.ActWhichKeyLayout:
		m.whichRows = !m.whichRows
	case keys.ActWhichKeyPending:
		m.whichPreview = !m.whichPreview
	default:
		return false
	}
	return true
}

// favoriteList returns the favorite models in catalog order; favorites the
// catalog does not list follow, sorted by id.
func (m *Model) favoriteList() []wire.ModelRef {
	var out []wire.ModelRef
	seen := map[wire.ModelRef]bool{}
	for _, e := range m.st.Models.Models {
		r := wire.ModelRef{ProviderID: e.ProviderID, ModelID: e.ModelID}
		if m.st.Favorites[r] && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	var rest []wire.ModelRef
	for r, on := range m.st.Favorites {
		if on && !seen[r] {
			rest = append(rest, r)
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		if rest[i].ProviderID != rest[j].ProviderID {
			return rest[i].ProviderID < rest[j].ProviderID
		}
		return rest[i].ModelID < rest[j].ModelID
	})
	return append(out, rest...)
}

// NextFavorite returns the model after (dir > 0) or before (dir < 0) cur in
// list, wrapping at the ends. When cur is not in list the first (or last)
// entry is returned. ok is false when list has fewer than 2 entries
// (Requirements 20.11 and 20.12).
func NextFavorite(list []wire.ModelRef, cur wire.ModelRef, dir int) (wire.ModelRef, bool) {
	n := len(list)
	if n < 2 {
		return wire.ModelRef{}, false
	}
	for i, r := range list {
		if r == cur {
			if dir >= 0 {
				return list[(i+1)%n], true
			}
			return list[(i-1+n)%n], true
		}
	}
	if dir >= 0 {
		return list[0], true
	}
	return list[n-1], true
}

func (m *Model) cycleFavorite(q *queue, dir int) {
	if k := m.st.Route.Kind; k != store.RouteHome && k != store.RouteSession {
		return
	}
	next, ok := NextFavorite(m.favoriteList(), m.st.Selection.Model, dir)
	if !ok {
		m.toast(q, store.ToastInfo, "Fewer than 2 favorite models. Mark favorites in the Models dialog first.")
		return
	}
	m.selectModel(q, next)
}

// toggleThemeMode switches between the light and dark palette and saves the
// mode. A failed save leaves the switched mode in place; the runner shows the
// failure reason (Requirements 20.13 and 20.14).
func (m *Model) toggleThemeMode(q *queue) {
	mode := "light"
	if m.st.Theme.Mode == "light" {
		mode = "dark"
	}
	m.st.Theme.Mode = mode
	m.st.Prefs.ThemeMode = mode
	m.push(q, Outcome{Effects: []store.Effect{store.NewEffect(store.EffSavePrefs, "key", "theme_mode", "value", mode)}})
}

// toggleTitle enables or disables terminal title updates, saves the choice and
// restores the launch title when disabling (Requirement 20.42).
func (m *Model) toggleTitle(q *queue) {
	m.st.Prefs.TerminalTitle = !m.st.Prefs.TerminalTitle
	on := m.st.Prefs.TerminalTitle
	if !on {
		q.cmds = append(q.cmds, m.restoreTitle()...)
	}
	v := "false"
	if on {
		v = "true"
	}
	m.push(q, Outcome{Effects: []store.Effect{store.NewEffect(store.EffSavePrefs, "key", "terminal_title", "value", v)}})
	if on {
		m.toast(q, store.ToastInfo, "Terminal title updates are on.")
	} else {
		m.toast(q, store.ToastInfo, "Terminal title updates are off.")
	}
}

// suspend stops the process with SIGTSTP through Bubble Tea, which restores
// the terminal first and re-enters the alternate screen on resume
// (Requirements 20.43 and 20.44).
func (m *Model) suspend(q *queue) {
	if !term.SuspendSupported(m.goos) {
		m.toast(q, store.ToastInfo, "Suspend is not available on this platform.")
		return
	}
	c := command{suspend: true}
	if r := m.restoreTitle(); len(r) > 0 {
		c.raw = r[0].raw
	}
	q.cmds = append(q.cmds, c)
}

// resumed redraws the current view after the process continued.
func (m *Model) resumed() {
	m.title, m.titlePushed = "", false
	m.frame = m.render()
}

func (m *Model) docsURL() string {
	if u := strings.TrimSpace(m.getenv(DocsURLEnv)); u != "" {
		return u
	}
	return DocsURL
}

func (m *Model) openDocs(q *queue) {
	m.push(q, Outcome{Effects: []store.Effect{store.NewEffect(EffOpenURL, "url", m.docsURL())}})
}

func (m *Model) stashPush(q *queue) {
	if k := m.st.Route.Kind; k != store.RouteHome && k != store.RouteSession {
		return
	}
	text := m.comp.Expand()
	if strings.TrimSpace(text) == "" {
		m.toast(q, store.ToastInfo, "Nothing to stash.")
		return
	}
	m.push(q, Outcome{Effects: []store.Effect{store.NewEffect(EffStashPush, "text", text)}})
}

// stashPop puts the newest stashed prompt into the composer (Requirement 4.13).
func (m *Model) stashPop(q *queue) {
	if k := m.st.Route.Kind; k != store.RouteHome && k != store.RouteSession {
		return
	}
	m.push(q, Outcome{Effects: []store.Effect{store.NewEffect(EffStashPop)}})
}

func (m *Model) stashPopped(q *queue, r StashPopped) {
	if !r.OK {
		m.toast(q, store.ToastInfo, "Stash is empty.")
		return
	}
	m.comp.SetText(r.Text)
}

func (m *Model) stashed(q *queue, r StashPushed) {
	if !r.OK {
		m.toast(q, store.ToastError, store.ErrorToastText("Could not stash the prompt."))
		return
	}
	if m.comp.Expand() == r.Text {
		m.comp.SetText("")
	}
	m.toast(q, store.ToastSuccess, "Prompt stashed.")
}

// ShellEffects configures RegisterShellEffects.
type ShellEffects struct {
	// Open opens a URL in the default browser; nil uses the platform opener.
	Open func(url string) error
	// Copy puts text on the clipboard; nil uses the terminal clipboard.
	Copy func(text string) error
}

// RegisterShellEffects registers the open-URL effect in r.
func RegisterShellEffects(r *Runner, o ShellEffects) {
	if o.Open == nil {
		o.Open = func(u string) error { return term.OpenURL(term.OpenEnv{GOOS: runtime.GOOS}, u) }
	}
	if o.Copy == nil {
		o.Copy = func(text string) error {
			_, err := term.Copy(term.ClipboardEnv{Out: os.Stdout, Getenv: os.Getenv, GOOS: runtime.GOOS}, text)
			return err
		}
	}
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	r.Custom[EffOpenURL] = func(_ context.Context, e store.Effect) []any {
		u := e.Args["url"]
		if err := o.Open(u); err == nil {
			return nil
		}
		text := "Could not open the browser. Documentation: " + u
		if o.Copy(u) == nil {
			text += " (copied to the clipboard)"
		}
		return []any{store.ToastShown{Level: store.ToastWarning, Text: text, At: r.now()}}
	}
}

// stashSink is the part of *statefiles.Store that saves a stash entry.
type stashSink interface {
	StashPush(statefiles.StashEntry) bool
}

// ---- missing working directory (Requirement 20.52) ----

// missingDir returns the working directory of the open session when the Core
// reports that it does not exist.
func (m *Model) missingDir() (string, bool) {
	if m.st.Route.Kind != store.RouteSession {
		return "", false
	}
	ss := m.st.Sessions[m.st.Route.SessionID]
	if ss == nil || !ss.Meta.DirectoryMissing {
		return "", false
	}
	return ss.Meta.Directory, true
}

// MissingDirLines draws the missing working directory screen for a w x h area.
func MissingDirLines(path string, w, h int) []string {
	if path == "" {
		path = "(unknown)"
	}
	lines := []string{"Working directory not found", ""}
	lines = append(lines, render.Wrap(path, max(w-2, 1))...)
	lines = append(lines, "", "This session's folder no longer exists, so no tool calls will run in it.", "",
		"Enter, Esc or h: go to the Home view", "p: choose another project")
	var out []string
	for _, l := range lines {
		out = append(out, render.Wrap(l, max(w, 1))...)
	}
	if len(out) > h {
		out = out[:h]
	}
	top := max((h-len(out))/2, 0)
	rows := make([]string, h)
	for i, l := range out {
		rows[top+i] = l
	}
	return rows
}

func (m *Model) missingDirKey(q *queue, c keys.Chord, text string) {
	switch {
	case c.Key == "esc" || c.Key == "enter" || text == "h":
		m.navigate(q, store.Route{Kind: store.RouteHome})
	case text == "p":
		m.navigate(q, navRoutes[keys.ActGoProjects])
	}
}

// ViewActions lists the actions the Session_View handles itself. The root
// passes them on to the view of the route (see runAction).
var ViewActions = []keys.Action{
	keys.ActSubmit, keys.ActNewline, keys.ActHistoryPrev, keys.ActHistoryNext, keys.ActInterrupt,
	keys.ActPageUp, keys.ActPageDown, keys.ActHalfPageUp, keys.ActHalfPageDown, keys.ActFirstMessage, keys.ActLastMessage,
	keys.ActToggleThink, keys.ActToggleTools, keys.ActToggleStamps, keys.ActSidebar,
	keys.ActUndo, keys.ActRedo, keys.ActCompact, keys.ActExport,
	keys.ActFind, keys.ActNextUserMessage, keys.ActPrevUserMessage, keys.ActLineUp, keys.ActLineDown,
	keys.ActCopySessionID, keys.ActCopyTranscript, keys.ActPermFullscreen,
	keys.ActComposerRedo, keys.ActComposerSelectAll, keys.ActComposerSelectLeft, keys.ActComposerSelectRight,
	keys.ActComposerSelectWordLeft, keys.ActComposerSelectWordRight, keys.ActComposerSelectLineStart,
	keys.ActComposerSelectLineEnd, keys.ActComposerBufferStart, keys.ActComposerBufferEnd,
	keys.ActComposerDeleteWordFwd, keys.ActComposerKillLineStart,
	keys.ActCopyLastAssistant, keys.ActSessionRename,
	keys.ActComposerUndo, keys.ActComposerMoveLeft, keys.ActComposerMoveRight, keys.ActComposerLineHome,
	keys.ActComposerLineEnd, keys.ActComposerVisualLineHome, keys.ActComposerVisualLineEnd,
	keys.ActComposerSelectVisualLineHome, keys.ActComposerSelectVisualLineEnd, keys.ActComposerSelectBufferStart,
	keys.ActComposerSelectBufferEnd, keys.ActComposerSelectUp, keys.ActComposerSelectDown,
	keys.ActComposerDeleteLine, keys.ActComposerDeleteLineEnd, keys.ActComposerDeleteChar,
	keys.ActComposerDeleteWordBack, keys.ActComposerWordForward, keys.ActComposerWordBack,
	keys.ActAutocompleteComplete, keys.ActAutocompletePrev, keys.ActAutocompleteNext,
}

// KeyMachineActions are the actions the key machine and the dialogs consume
// before the root dispatches anything: the leader key arms the machine, and
// the cancel and terminal-close keys act inside dialogs.
var KeyMachineActions = []keys.Action{keys.ActLeader, keys.ActDialogCancel, keys.ActTerminalClose}

// ActionHandled reports whether the root runs a: it opens a dialog or route,
// cycles agent or model, or is a shell command. Actions in ViewActions and
// KeyMachineActions are handled elsewhere.
func ActionHandled(a keys.Action) bool {
	switch a {
	case keys.ActExit, keys.ActHome, keys.ActSessionNew, keys.ActEditor, keys.ActAgentNext, keys.ActAgentPrev,
		keys.ActModelCycle, keys.ActModelCycleRev, keys.ActFavoriteNext, keys.ActFavoritePrev,
		keys.ActThemeModeToggle, keys.ActTitleToggle, keys.ActSuspend, keys.ActOpenDocs, keys.ActStashPush, keys.ActStashPop,
		keys.ActSearch, keys.ActTabNext, keys.ActTabPrev, keys.ActTabClose, keys.ActTabReopen,
		keys.ActWhichKeyToggle, keys.ActWhichKeyLayout, keys.ActWhichKeyPending:
		return true
	}
	if _, ok := tabSlot(string(a)); ok {
		return true
	}
	if _, ok := navRoutes[a]; ok {
		return true
	}
	if _, ok := rootDialogs[a]; ok {
		return true
	}
	ext.mu.RLock()
	_, ok := ext.handlers[a] // registered with RegisterHandlers
	ext.mu.RUnlock()
	return ok || keys.Unavailable(a) // answered with a toast
}
