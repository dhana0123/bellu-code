package panels

import (
	"fmt"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// TermEventKind says what a TermEvent reports.
type TermEventKind int

// Terminal events.
const (
	TermAttached TermEventKind = iota // the WebSocket is open
	TermOutput                        // the shell wrote Data
	TermIdle                          // a read ended without data; the panel reads again after the next key
	TermWritten                       // a write finished
	TermClosed                        // the connection ended; Err is empty when the shell exited
	TermFailed                        // the attach failed; Err is the reason
)

// TermEvent is the result of a terminal effect.
type TermEvent struct {
	dialogs.Msg
	ID   string
	Kind TermEventKind
	Data []byte
	Err  string
}

// TermKeys are the display texts of the panel's keys, shown in its hint line.
// An empty text leaves the key out of the hint.
type TermKeys struct {
	Hide, Full, Select, New, Tabs string
}

// Terminal is the terminal panel (Requirements 10.7 and 21.17 to 21.30). It is
// a view of the Terminal_Tabs that a TermHub keeps for the session: it forwards
// every key and its size to the shown tab, scrolls the scrollback, and offers
// the tab row with the Terminals, Shells and Subagents tabs. The close key
// closes the shown tab, which ends its shell; the hide key closes only the
// panel and leaves every shell connected. When a connection fails or drops the
// tab keeps its last screen and shows why: n starts another terminal, r
// attaches the same tab again, esc closes it.
type Terminal struct {
	emitter
	hub      *TermHub
	set      *termSet
	closeKey string
	keys     TermKeys
	prof     theme.Profile
	style    *termStyle
	styled   bool
	clock    func() time.Time

	// Size of the panel's text area; the screen gets what the chrome leaves.
	boxW, boxH int

	top      int // tab of the tab row
	tabFocus bool
	jobs     jobsView
}

var (
	_ dialogs.Dialog       = (*Terminal)(nil)
	_ dialogs.Emitter      = (*Terminal)(nil)
	_ dialogs.Updater      = (*Terminal)(nil)
	_ dialogs.MouseHandler = (*Terminal)(nil)
)

// NewTerminal creates the panel on a hub of its own and asks the app to attach.
// cols and rows are the size of the screen area; closeKey is the display text
// of the panel-close shortcut.
func NewTerminal(base, session string, cols, rows int, closeKey string) *Terminal {
	return NewTerminalIn(NewTermHub(), base, session, cols, rows, closeKey)
}

// NewTerminalIn creates the panel as a view of the session's tabs on hub. When
// the session has none, it adds the first and asks the app to attach it; when
// it has some (the panel was hidden), it shows them as they are.
func NewTerminalIn(hub *TermHub, base, session string, cols, rows int, closeKey string) *Terminal {
	t := &Terminal{hub: hub, closeKey: closeKey, clock: time.Now}
	t.set = hub.set(session, base, cols, rows)
	t.jobs.session = session
	t.boxW, t.boxH = max(cols, 1), max(rows, 1)+2
	rememberHub(session, hub)
	if len(t.set.tabs) == 0 {
		t.set.setSize(cols, rows)
		_, fx := t.set.addTab()
		t.em.Effects = append(t.em.Effects, fx...)
	}
	if t.set.focusTabs {
		t.set.focusTabs, t.tabFocus = false, true
	}
	t.syncSize()
	return t
}

// SetProfile sets the theme profile that colors the panel; the zero profile
// draws plain text.
func (t *Terminal) SetProfile(p theme.Profile) { t.prof, t.styled = p, false }

// SetKeys sets the key texts of the hint line.
func (t *Terminal) SetKeys(k TermKeys) { t.keys = k }

// SetClock replaces the clock that computes the age of shell commands.
func (t *Terminal) SetClock(now func() time.Time) { t.clock = now }

func (t *Terminal) now() time.Time { return t.clock() }

func (t *Terminal) st() *termStyle {
	if !t.styled {
		t.style, t.styled = newTermStyle(t.prof), true
	}
	return t.style
}

func (t *Terminal) tab() *termTab { return t.set.cur() }

// ID returns the attach id of the shown tab.
func (t *Terminal) ID() string { return t.tab().id }

// Error returns the error the shown tab shows, "" when none.
func (t *Terminal) Error() string { return t.tab().err }

// Attached reports whether the shown tab's connection is open.
func (t *Terminal) Attached() bool { return t.tab().state == termAttached }

// Size returns the size of the screen area.
func (t *Terminal) Size() (cols, rows int) { return t.set.cols, t.set.rows }

// Lines returns the screen rows of the shown tab without styling, for tests.
func (t *Terminal) Lines() []string { return t.tab().scr.Lines(false) }

// Tabs returns the number of Terminal_Tabs of the session.
func (t *Terminal) Tabs() int { return len(t.set.tabs) }

// Fullscreen reports whether the panel is full screen.
func (t *Terminal) Fullscreen() bool { return t.set.full }

// chrome is the number of rows the panel draws besides the screen: the tab row,
// the hint line and, with several Terminal_Tabs, the row that lists them.
func (t *Terminal) chrome() int { return chromeFor(len(t.set.tabs)) }

func chromeFor(tabs int) int {
	if tabs > 1 {
		return 3
	}
	return 2
}

// syncSize gives every shell the screen size the panel wants now.
func (t *Terminal) syncSize() { t.syncSizeFor(len(t.set.tabs)) }

// syncSizeFor is syncSize for a panel that shows the given number of tabs.
func (t *Terminal) syncSizeFor(tabs int) {
	chrome := chromeFor(tabs)
	cols, rows := t.boxW, t.boxH-chrome
	if t.set.full && t.hub.areaW > 0 && t.hub.areaH > 0 {
		cols, rows = t.hub.areaW, t.hub.areaH-chrome
	}
	cols, rows = max(cols, 1), max(rows, 1)
	if cols != t.set.cols || rows != t.set.rows {
		t.set.setSize(cols, rows)
	}
}

// Drain implements dialogs.Emitter. A size change that the Core does not know
// yet is sent with whatever else is pending.
func (t *Terminal) Drain() dialogs.Emission {
	t.syncSize()
	t.em.Effects = append(t.em.Effects, t.set.resizeEffects()...)
	return t.emitter.Drain()
}

func (t *Terminal) add(fx []store.Effect) { t.em.Effects = append(t.em.Effects, fx...) }

// Update implements dialogs.Updater.
func (t *Terminal) Update(msg any) dialogs.Result {
	switch v := msg.(type) {
	case dialogs.Resized:
		t.boxW, t.boxH = max(v.Cols, 1), max(v.Rows, 1)
		t.syncSize()
	case TermEvent:
		t.add(t.hub.Event(v))
	default:
		t.updateJobs(msg)
	}
	return dialogs.Result{}
}

// Mouse implements dialogs.MouseHandler: the wheel scrolls the scrollback
// while the terminal tab shows the main screen, and the list on the other tabs.
func (t *Terminal) Mouse(m dialogs.Mouse) dialogs.Result {
	if m.Wheel == 0 {
		return dialogs.Result{}
	}
	if t.top != topTerminals {
		t.jobs.cursor[t.top] += m.Wheel
		t.jobs.clamp(t.top)
		return dialogs.Result{}
	}
	t.tab().scr.ScrollView(-m.Wheel * wheelLines)
	return dialogs.Result{}
}

// wheelLines is the number of scrollback lines one wheel notch moves.
const wheelLines = 3

// closeTab ends the shown tab. It returns Done when no tab is left.
func (t *Terminal) closeTab() dialogs.Result {
	fx, empty := t.hub.closeTab(t.set)
	t.add(fx)
	t.top, t.tabFocus = topTerminals, false
	t.syncSize()
	return dialogs.Result{Done: empty}
}

func (t *Terminal) newTab() {
	t.syncSizeFor(len(t.set.tabs) + 1) // the new shell starts at the size the tab list leaves
	_, fx := t.set.addTab()
	t.add(fx)
	t.top, t.tabFocus = topTerminals, false
	t.syncSize()
}

// Key implements dialogs.Dialog.
func (t *Terminal) Key(k dialogs.Key) dialogs.Result {
	if t.set.picked { // the terminal list chose a tab: its keys go there
		t.set.picked, t.top, t.tabFocus = false, topTerminals, false
	}
	switch k.Action {
	case keys.ActTerminalClose:
		return t.closeTab()
	case keys.ActTerminalHide, keys.ActTerminalToggle:
		return dialogs.Result{Done: true}
	case keys.ActTerminalFullscreen:
		t.set.full = !t.set.full
		t.syncSize()
		return dialogs.Result{}
	case keys.ActTerminalSelect:
		t.em.Msgs = append(t.em.Msgs, store.DialogOpened{Dialog: SelectDialogState(t.set.session)})
		return dialogs.Result{}
	case keys.ActTerminalNew:
		t.newTab()
		return dialogs.Result{}
	case keys.ActTerminalTabs:
		t.tabFocus = !t.tabFocus
		return dialogs.Result{}
	}
	if t.tabFocus {
		return t.tabRowKey(k)
	}
	if t.top != topTerminals {
		return t.jobKey(k)
	}
	return t.terminalKey(k)
}

// tabRowKey handles a key while the tab row has the focus.
func (t *Terminal) tabRowKey(k dialogs.Key) dialogs.Result {
	switch {
	case k.Is("left"):
		t.switchTop((t.top + topCount - 1) % topCount)
	case k.Is("right"):
		t.switchTop((t.top + 1) % topCount)
	case k.Is("down"), k.Is("enter"):
		t.tabFocus = false
	case k.Cancel():
		t.tabFocus = false
	}
	return dialogs.Result{}
}

func (t *Terminal) terminalKey(k dialogs.Key) dialogs.Result {
	tb := t.tab()
	scr := tb.scr
	if !scr.Alt() { // a full-screen program gets the scroll keys
		switch {
		case k.Is("pgup"):
			scr.ScrollView(max(t.set.rows-1, 1))
			return dialogs.Result{}
		case k.Is("pgdn"):
			scr.ScrollView(-max(t.set.rows-1, 1))
			return dialogs.Result{}
		}
	}
	switch tb.state {
	case termEnded:
		switch {
		case k.Cancel(), k.Is("enter"):
			return t.closeTab()
		case k.Is("r"):
			scr.ViewToBottom()
			t.add(tb.attach(t.set.session, t.set.cols, t.set.rows))
		case k.Is("n"):
			t.newTab()
		}
	case termAttached:
		scr.ViewToBottom() // Requirement 21.19: any other key returns the view to the bottom
		if b := KeyBytes(k); b != "" {
			tb.outbuf = append(tb.outbuf, b...)
			t.add(tb.flush())
		}
	}
	return dialogs.Result{}
}

// ---- drawing ----

// paint draws text in the color of a Bellu_Theme token; without color it is
// bold, and with no profile it is plain.
func (t *Terminal) paint(tok theme.Token, text string) string {
	st := t.st()
	switch {
	case st == nil:
		return text
	case st.noColor:
		return "\x1b[1m" + text + reset
	}
	return "\x1b[" + st.colorSGR(st.token(tok), true) + "m" + text + reset
}

// focus marks the selected row of a list.
func (t *Terminal) focus(line string) string {
	if st := t.st(); st != nil && !st.noColor {
		return t.paint("primary", line)
	}
	return reverse + line + reset
}

func (t *Terminal) weak(text string) string {
	st := t.st()
	switch {
	case st == nil:
		return text
	case st.noColor:
		return "\x1b[2m" + text + reset
	}
	return t.paint("text-weak", text)
}

// tabRow draws Terminals, Shells and Subagents; the active tab is in the
// primary token (Requirement 21.25).
func (t *Terminal) tabRow() string {
	var parts []string
	for i, name := range topNames {
		label := name
		if i == topTerminals && len(t.set.tabs) > 1 {
			label = fmt.Sprintf("%s (%d)", name, len(t.set.tabs))
		}
		switch {
		case i != t.top:
			parts = append(parts, label)
		case t.st() == nil:
			parts = append(parts, "["+label+"]")
		case t.st().noColor: // no color: a symbol and an attribute mark the tab
			parts = append(parts, t.paint("primary", "["+label+"]"))
		default:
			parts = append(parts, t.paint("primary", label))
		}
	}
	return strings.Join(parts, "  ")
}

func (t *Terminal) header(w int) string {
	tb := t.tab()
	left := t.tabRow()
	if t.top == topTerminals {
		left += "  (" + tb.status() + ")"
	}
	right := ""
	if t.top == topTerminals {
		right = tb.scr.ScrollIndicator()
	}
	if right == "" {
		return fit(left, w)
	}
	pad := w - render.Width(left) - render.Width(right)
	if pad < 2 {
		return fit(left, w)
	}
	return left + strings.Repeat(" ", pad) + t.weak(right)
}

// listRow draws the row that names the Terminal_Tabs when there are several.
func (t *Terminal) listRow(w int) string {
	var parts []string
	for i, tb := range t.set.tabs {
		s := fmt.Sprintf("%d:%s", tb.n, tb.title())
		if i == t.set.active {
			s = t.paint("primary", s+"*")
		}
		parts = append(parts, s)
	}
	return fit(strings.Join(parts, "  "), w)
}

func (t *Terminal) hint() string {
	switch {
	case t.tabFocus:
		return "left/right switch tab  down or esc back  " + t.keysHint(t.keys.Tabs, "tab row")
	case t.top == topShells:
		return "up/down move  x kill  r reload  esc terminal"
	case t.top == topSubagents:
		return "up/down move  enter open  r reload  esc terminal"
	}
	parts := []string{fmt.Sprintf("%s close", t.closeKey)}
	for _, p := range []struct{ key, what string }{
		{t.keys.Hide, "hide"}, {t.keys.Full, "full"}, {t.keys.Select, "select"},
		{t.keys.New, "new"}, {t.keys.Tabs, "tabs"},
	} {
		if p.key != "" {
			parts = append(parts, p.key+" "+p.what)
		}
	}
	return strings.Join(parts, "  ")
}

func (t *Terminal) keysHint(key, what string) string {
	if key == "" {
		return ""
	}
	return key + " " + what
}

// terminalLines draws the screen of the shown tab and what it has to say about
// its connection, in at most room rows.
func (t *Terminal) terminalLines(w, room int) []string {
	tb := t.tab()
	var msg []string
	if tb.state == termEnded {
		if tb.lost {
			msg = append(msg, fit(t.paint("error", "Terminal disconnected"), w))
		}
		for _, l := range render.Wrap("! "+tb.err+"  n new terminal  r attach again, esc close", w) {
			msg = append(msg, fit(t.paint("error", l), w))
		}
	}
	lines := tb.scr.render(t.st(), tb.state == termAttached)
	space := max(room-len(msg), 0)
	if len(lines) > space {
		lines = lines[:space]
	}
	out := make([]string, 0, room)
	for _, l := range lines {
		out = append(out, fit(l, w))
	}
	return append(out, msg...)
}

// body draws the panel in w columns and h rows.
func (t *Terminal) body(w, h int) []string {
	out := []string{t.header(w)}
	if len(t.set.tabs) > 1 {
		out = append(out, t.listRow(w))
	}
	room := max(h-len(out)-1, 0)
	var content []string
	if t.top == topTerminals {
		content = t.terminalLines(w, room)
	} else {
		content = t.jobLines(w, room)
	}
	if len(content) > room {
		content = content[:room]
	}
	out = append(out, content...)
	for len(out) < h-1 {
		out = append(out, "")
	}
	out = append(out, fit(t.weak(t.hint()), w))
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// Render implements dialogs.Dialog. A full-screen panel draws across the whole
// terminal area through TakeFullFrame and leaves its box empty.
func (t *Terminal) Render(w, h int) []string {
	t.boxW, t.boxH = max(w, 1), max(h, 1)
	if t.set.picked {
		t.set.picked, t.top, t.tabFocus = false, topTerminals, false
	}
	t.syncSize()
	if t.set.full && t.hub.areaW > 0 && t.hub.areaH > 0 {
		publishFull(t.body(t.hub.areaW, t.hub.areaH))
		return make([]string, h)
	}
	return t.body(w, h)
}

var namedKeyBytes = map[string]string{
	"enter": "\r", "tab": "\t", "backspace": "\x7f", "esc": "\x1b", "space": " ",
	"up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D",
	"home": "\x1b[H", "end": "\x1b[F", "pgup": "\x1b[5~", "pgdn": "\x1b[6~",
	"delete": "\x1b[3~", "insert": "\x1b[2~",
	"f1": "\x1bOP", "f2": "\x1bOQ", "f3": "\x1bOR", "f4": "\x1bOS",
	"f5": "\x1b[15~", "f6": "\x1b[17~", "f7": "\x1b[18~", "f8": "\x1b[19~",
	"f9": "\x1b[20~", "f10": "\x1b[21~", "f11": "\x1b[23~", "f12": "\x1b[24~",
}

// KeyBytes returns the bytes a shell expects for a key press, "" for keys it
// has no encoding for.
func KeyBytes(k dialogs.Key) string {
	c := k.Chord
	if c.Key == "" {
		return k.Text // pasted or multi-rune text
	}
	if k.Text != "" && !c.Ctrl && !c.Alt {
		return k.Text
	}
	if c.Shift && c.Key == "tab" {
		return "\x1b[Z"
	}
	var b string
	if n, ok := namedKeyBytes[c.Key]; ok {
		b = n
		if c.Ctrl && c.Key == "space" {
			b = "\x00"
		}
	} else if r := []rune(c.Key); len(r) == 1 {
		ch := r[0]
		switch {
		case c.Ctrl && ch >= 'a' && ch <= 'z':
			b = string(rune(ch - 'a' + 1))
		case c.Ctrl && ch >= 'A' && ch <= 'Z':
			b = string(rune(ch - 'A' + 1))
		case c.Ctrl && ch == '[':
			b = "\x1b"
		case c.Ctrl && ch == '\\':
			b = "\x1c"
		case c.Ctrl && ch == '^':
			b = "\x1e"
		case c.Ctrl && ch == '_':
			b = "\x1f"
		case c.Ctrl:
			return ""
		default:
			b = string(ch)
		}
	}
	if b != "" && c.Alt && !strings.HasPrefix(b, "\x1b") {
		b = "\x1b" + b
	}
	return b
}
