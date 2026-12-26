package panels

import (
	"fmt"
	"strconv"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Terminal_Tabs (Requirements 21.22 to 21.26). A session can have several
// shells. Each Terminal_Tab owns one WebSocket and one screen, and a tab stays
// connected while the panel is hidden: the Terminal dialog is only a view of
// the tabs a TermHub keeps, so closing the dialog with the hide key does not
// end a shell. Closing a tab does.

// KindTerminalSelect is the dialog that lists the Terminal_Tabs of a session.
const KindTerminalSelect store.DialogKind = "panel.terminal_select"

type termState int

const (
	termAttaching termState = iota
	termAttached
	termEnded // closed or failed: the panel stays open to show why
)

// termTab is one shell of the session.
type termTab struct {
	base    string // identity of the tab; the attach id adds a counter
	gen     int
	id      string
	n       int // number shown to the user, from 1
	state   termState
	err     string
	lost    bool // the connection ended after it was open (Requirement 21.30)
	scr     *screen
	reading bool
	writing bool
	outbuf  []byte

	sentCols, sentRows int // size the Core was told
}

func (tb *termTab) title() string {
	if tb.scr.title != "" {
		return tb.scr.title
	}
	return "Terminal " + strconv.Itoa(tb.n)
}

func (tb *termTab) status() string {
	return map[termState]string{termAttaching: "attaching…", termAttached: "attached", termEnded: "detached"}[tb.state]
}

func eff(kind store.EffectKind, kv ...string) store.Effect { return store.NewEffect(kind, kv...) }

// attach asks the app to open the WebSocket again, under a new attach id.
func (tb *termTab) attach(session string, cols, rows int) []store.Effect {
	tb.gen++
	tb.id = tb.base + "#" + strconv.Itoa(tb.gen)
	tb.state, tb.err, tb.lost, tb.reading, tb.writing, tb.outbuf = termAttaching, "", false, false, false, nil
	tb.sentCols, tb.sentRows = cols, rows
	return []store.Effect{eff(EffTermAttach, "term_id", tb.id, "session_id", session,
		"cols", strconv.Itoa(cols), "rows", strconv.Itoa(rows))}
}

// event applies the result of a terminal effect and returns the effects that
// follow from it.
func (tb *termTab) event(v TermEvent) []store.Effect {
	switch v.Kind {
	case TermAttached:
		tb.state, tb.reading = termAttached, true
		return []store.Effect{eff(EffTermRead, "term_id", tb.id)}
	case TermOutput:
		tb.scr.Write(v.Data)
		tb.scr.ViewToBottom() // Requirement 21.19: output returns the view to the bottom
		return []store.Effect{eff(EffTermRead, "term_id", tb.id)}
	case TermIdle:
		tb.reading = false
	case TermWritten:
		tb.writing = false
		return tb.flush()
	case TermClosed:
		tb.state, tb.reading, tb.lost = termEnded, false, true
		tb.err = "The terminal connection ended: the shell exited."
		if v.Err != "" {
			tb.err = "The terminal connection dropped: " + v.Err
		}
	case TermFailed:
		tb.state, tb.reading = termEnded, false
		tb.err = "Could not attach the terminal: " + v.Err
	}
	return nil
}

// flush sends the buffered keys when no write is in flight.
func (tb *termTab) flush() []store.Effect {
	if tb.writing || len(tb.outbuf) == 0 || tb.state != termAttached {
		return nil
	}
	out := []store.Effect{eff(EffTermWrite, "term_id", tb.id, "data", string(tb.outbuf))}
	tb.outbuf, tb.writing = nil, true
	if !tb.reading {
		tb.reading = true
		out = append(out, eff(EffTermRead, "term_id", tb.id))
	}
	return out
}

// termSet is the Terminal_Tabs of one session and what the panel shows of them.
type termSet struct {
	session    string
	baseRoot   string
	tabs       []*termTab
	active     int
	next       int // number of the next tab
	cols, rows int // size of the screen area, the same for every tab
	full       bool
	picked     bool // the select dialog chose a tab since the panel last looked
	focusTabs  bool // the next panel starts with the focus on the tab row
}

func (s *termSet) cur() *termTab {
	if len(s.tabs) == 0 {
		return nil
	}
	return s.tabs[clamp(s.active, 0, len(s.tabs)-1)]
}

func (s *termSet) setSize(cols, rows int) {
	s.cols, s.rows = max(cols, 1), max(rows, 1)
	for _, tb := range s.tabs {
		tb.scr.resize(s.cols, s.rows)
	}
}

// addTab creates a tab with a new shell and makes it the active one.
func (s *termSet) addTab() (*termTab, []store.Effect) {
	s.next++
	base := s.baseRoot
	if s.next > 1 {
		base = fmt.Sprintf("%s.%d", s.baseRoot, s.next)
	}
	tb := &termTab{base: base, n: s.next, scr: newScreen(s.cols, s.rows)}
	s.tabs = append(s.tabs, tb)
	s.active = len(s.tabs) - 1
	return tb, tb.attach(s.session, s.cols, s.rows)
}

// resizeEffects tells the Core the size of every attached tab that has not
// heard it yet.
func (s *termSet) resizeEffects() []store.Effect {
	var out []store.Effect
	for _, tb := range s.tabs {
		if tb.state == termAttached && (tb.sentCols != s.cols || tb.sentRows != s.rows) {
			tb.sentCols, tb.sentRows = s.cols, s.rows
			out = append(out, eff(EffTermResize, "term_id", tb.id, "cols", strconv.Itoa(s.cols), "rows", strconv.Itoa(s.rows)))
		}
	}
	return out
}

// TermHub keeps the Terminal_Tabs of every session. The app owns one and
// routes the terminal effect results to it, whether or not the panel is shown.
// It is used from the update goroutine only.
type TermHub struct {
	sets  map[string]*termSet
	areaW int // size of the area below the tab strip, for the full-screen panel
	areaH int
}

// NewTermHub creates an empty hub.
func NewTermHub() *TermHub { return &TermHub{sets: map[string]*termSet{}} }

// SetArea tells the hub the size of the terminal area the full-screen panel
// fills.
func (h *TermHub) SetArea(w, rows int) { h.areaW, h.areaH = w, rows }

// Tabs returns the number of Terminal_Tabs of the session.
func (h *TermHub) Tabs(session string) int {
	if s := h.sets[session]; s != nil {
		return len(s.tabs)
	}
	return 0
}

// Active returns the 1-based number of the shown tab of the session, 0 when it
// has none.
func (h *TermHub) Active(session string) int {
	if s := h.sets[session]; s != nil && s.cur() != nil {
		return s.cur().n
	}
	return 0
}

// Fullscreen reports whether the panel of the session is full screen.
func (h *TermHub) Fullscreen(session string) bool {
	s := h.sets[session]
	return s != nil && s.full
}

// ToggleFullscreen switches the full-screen state of the session's panel and
// returns the new state. The size reaches the shell with the panel's next
// Drain.
func (h *TermHub) ToggleFullscreen(session string) bool {
	s := h.set(session, "", 0, 0)
	s.full = !s.full
	return s.full
}

// FocusTabs makes the next panel of the session start with the focus on the
// tab row.
func (h *TermHub) FocusTabs(session string) { h.set(session, "", 0, 0).focusTabs = true }

// NewTab adds a Terminal_Tab to the session and returns the effect that
// attaches it. It does nothing and reports false when the session has no tab
// yet: the panel creates the first one when it opens.
func (h *TermHub) NewTab(session string) ([]store.Effect, bool) {
	s := h.sets[session]
	if s == nil || len(s.tabs) == 0 {
		return nil, false
	}
	_, fx := s.addTab()
	return fx, true
}

// Event applies the result of a terminal effect to the tab it belongs to and
// returns the effects that follow. An event of a tab that is gone, or of an
// earlier attach of a tab, changes nothing.
func (h *TermHub) Event(ev TermEvent) []store.Effect {
	for _, s := range h.sets {
		for _, tb := range s.tabs {
			if tb.id == ev.ID {
				return tb.event(ev)
			}
		}
	}
	return nil
}

// set returns the tab set of the session, created empty when missing. cols and
// rows give the screen size of a new set.
func (h *TermHub) set(session, base string, cols, rows int) *termSet {
	s := h.sets[session]
	if s == nil {
		s = &termSet{session: session, baseRoot: base, cols: max(cols, 1), rows: max(rows, 1)}
		h.sets[session] = s
	}
	return s
}

// closeTab ends the active tab and returns the effect that closes its socket.
// It reports whether the session has no tab left; the set is dropped then.
func (h *TermHub) closeTab(s *termSet) (fx []store.Effect, empty bool) {
	tb := s.cur()
	if tb == nil {
		delete(h.sets, s.session)
		return nil, true
	}
	fx = []store.Effect{eff(EffTermClose, "term_id", tb.id)}
	i := clamp(s.active, 0, len(s.tabs)-1)
	s.tabs = append(s.tabs[:i], s.tabs[i+1:]...)
	s.active = clamp(i, 0, max(len(s.tabs)-1, 0))
	if len(s.tabs) == 0 {
		delete(h.sets, s.session)
		return fx, true
	}
	return fx, false
}

// ---- the terminal list dialog (Requirement 21.23) ----

var (
	hubsMu sync.Mutex
	hubs   = map[string]*TermHub{} // the hub of the panel opened last for a session
)

func rememberHub(session string, h *TermHub) {
	hubsMu.Lock()
	hubs[session] = h
	hubsMu.Unlock()
}

func hubOf(session string) *TermHub {
	hubsMu.Lock()
	defer hubsMu.Unlock()
	return hubs[session]
}

func init() {
	Register(KindTerminalSelect, selectFactory)
}

// SelectDialogState is the state the terminal panel pushes to open the list of
// its tabs.
func SelectDialogState(session string) store.DialogState {
	return store.DialogState{Kind: KindTerminalSelect, Args: map[string]string{"session": session}}
}

func selectFactory(_ dialogs.Env, d store.DialogState) *dialogs.Entry {
	session := d.Args["session"]
	h := hubOf(session)
	var s *termSet
	if h != nil {
		s = h.sets[session]
	}
	if s == nil || len(s.tabs) == 0 {
		return nil
	}
	items := make([]dialogs.Item, len(s.tabs))
	for i, tb := range s.tabs {
		hint := tb.status()
		if i == s.active {
			hint += "  shown"
		}
		items[i] = dialogs.Item{ID: strconv.Itoa(i), Title: fmt.Sprintf("%d  %s", tb.n, tb.title()), Hint: hint}
	}
	sel := dialogs.NewSelect("Terminals", items)
	sel.SetCursor(s.active)
	return &dialogs.Entry{Dialog: sel, Done: func(_ dialogs.Env, r dialogs.Result) dialogs.Followup {
		id, _ := r.Value.(string)
		i, err := strconv.Atoi(id)
		if !r.Accepted || err != nil || i < 0 || i >= len(s.tabs) || h.sets[session] != s {
			return dialogs.Followup{}
		}
		s.active, s.picked = i, true
		return dialogs.Followup{}
	}}
}

// ---- the full-screen frame (Requirement 21.21) ----

var fullFrame struct {
	mu   sync.Mutex
	rows []string
}

func publishFull(rows []string) {
	fullFrame.mu.Lock()
	fullFrame.rows = rows
	fullFrame.mu.Unlock()
}

// TakeFullFrame returns the rows that the full-screen terminal panel drew in
// the last render, and forgets them, so the app draws them over the whole
// terminal area once per render. It returns nil when the panel is not full
// screen.
func TakeFullFrame() []string {
	fullFrame.mu.Lock()
	defer fullFrame.mu.Unlock()
	r := fullFrame.rows
	fullFrame.rows = nil
	return r
}
