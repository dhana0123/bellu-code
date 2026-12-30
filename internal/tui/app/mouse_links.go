package app

import (
	"context"
	"runtime"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Clickable links and the Media_Gallery action (Requirements 22.18 to 22.20 and
// 22.30 to 22.32).

// EffOpenLink opens the address of a Link_Span (arg: url) with the browser
// opener. When the opener fails, an info toast shows the address.
const EffOpenLink store.EffectKind = "open_link"

// LinkOpener opens an address in the browser. Tests replace it.
var LinkOpener = func(u string) error {
	return term.OpenURL(term.OpenEnv{GOOS: runtime.GOOS}, u)
}

// linkPress is the left press that a click starts.
type linkPress struct {
	set  bool
	x, y int
	mod  tea.KeyMod
}

// lastPress is the left press of the click in progress. The UI loop is single
// threaded, so one value is enough.
var lastPress linkPress

func init() {
	// Before the drag selection (priority 20), so that a release still sees the
	// selection state of the gesture (Requirement 21.90).
	RegisterMsgHandler("mouse_links", 10, mouseLinks)
	RegisterEffect(EffOpenLink, func(_ context.Context, r *Runner, e store.Effect) []any {
		u := e.Args["url"]
		if err := LinkOpener(u); err != nil {
			return []any{store.ToastShown{Level: store.ToastInfo, Text: "Could not open the browser. Address: " + u, At: r.now()}}
		}
		return nil
	})
	RegisterHandlers(map[keys.Action]Handler{keys.ActViewMedia: viewMedia})
}

// mouseLinks resolves the click on a Link_Span. A click is a press and a
// release on the same cell, with the left button, no modifier key and no text
// selection (Requirement 22.31). It also keeps the session predicate of the
// Timeline and the gallery action in step with the state.
func mouseLinks(m *Model, _ Env, msg any) (Outcome, bool) {
	switch v := msg.(type) {
	case tea.MouseMotionMsg, tea.MouseWheelMsg:
		return Outcome{}, false
	case tea.MouseClickMsg:
		mm := tea.Mouse(v)
		if mm.Button == tea.MouseLeft {
			lastPress = linkPress{set: true, x: mm.X, y: mm.Y, mod: mm.Mod}
		} else {
			lastPress = linkPress{}
		}
		return Outcome{}, false
	case tea.MouseReleaseMsg:
		mm := tea.Mouse(v)
		p := lastPress
		lastPress = linkPress{}
		if !p.set || mm.Button != tea.MouseLeft || p.mod != 0 || mm.Mod != 0 || p.x != mm.X || p.y != mm.Y {
			return Outcome{}, false
		}
		if out, ok := m.clickLink(mm.X, mm.Y); ok {
			return out, true
		}
		return m.clickRelease(mm.X, mm.Y)
	}
	m.syncLinkState()
	return Outcome{}, false
}

// clickLink opens the Link_Span under the screen cell (x, y), if any.
func (m *Model) clickLink(x, y int) (Outcome, bool) {
	s := m.mx.sel
	if !m.mouseEnabled() || len(m.live) > 0 || s.dragged || s.shown {
		return Outcome{}, false
	}
	if _, hit := m.toastAt(x, y); hit {
		return Outcome{}, false
	}
	m.syncLinkState()
	lay := m.layout()
	p, ok := m.paneAt(lay, x, y)
	if !ok || p.Pane != PaneTimeline {
		return Outcome{}, false
	}
	screen := m.bodyRows(lay)
	var lines []string
	for yy := p.Rect.Y; yy < p.Rect.Y+p.Rect.H; yy++ {
		row := ""
		if yy >= 0 && yy < len(screen) {
			row = screen[yy]
		}
		lines = append(lines, row)
	}
	lc, ok := timeline.LinkAtIn(lines, p.Rect.X, p.Rect.X+p.Rect.W, y-p.Rect.Y, x)
	if !ok {
		return Outcome{}, false
	}
	switch lc.Kind {
	case timeline.LinkURL:
		return Outcome{Effects: []store.Effect{store.NewEffect(EffOpenLink, "url", lc.Target)}}, true
	case timeline.LinkSession:
		if !m.sessionListed(lc.Target) {
			return Outcome{}, false
		}
		if m.st.Route.Kind == store.RouteSession && m.st.Route.SessionID == lc.Target {
			return Outcome{}, true // the active session: nothing to switch
		}
		return Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: lc.Target}}}}, true
	}
	return Outcome{}, false
}

// clickRelease passes the release of a click to the route view, for the rows
// that act on release rather than on press: a subagent notice row opens its
// child session (Requirement 22.27). The guards are those of clickLink.
func (m *Model) clickRelease(x, y int) (Outcome, bool) {
	s := m.mx.sel
	if !m.mouseEnabled() || len(m.live) > 0 || s.dragged || s.shown {
		return Outcome{}, false
	}
	if _, hit := m.toastAt(x, y); hit {
		return Outcome{}, false
	}
	lay := m.layout()
	if p, ok := m.paneAt(lay, x, y); !ok || p.Pane != PaneTimeline {
		return Outcome{}, false
	}
	mv, ok := m.reg.view(m.st.Route).(MouseView)
	if !ok {
		return Outcome{}, false
	}
	ev := dialogs.Mouse{X: x, Y: y, Release: true}
	if y < lay.Body.Y || y >= lay.Body.Y+lay.Body.H {
		return Outcome{}, false
	}
	ev.Y -= lay.Body.Y
	if !m.insetMouse(lay, &ev) {
		return Outcome{}, false
	}
	if sh := m.stripH(lay); sh > 0 {
		if ev.Y < sh {
			return Outcome{}, false
		}
		ev.Y -= sh
	}
	out := mv.Mouse(m.env(), ev)
	return out, len(out.Msgs) > 0 || len(out.Effects) > 0
}

// sessionListed reports whether the loaded session list holds id.
func (m *Model) sessionListed(id string) bool {
	for _, s := range m.st.SessionList {
		if s.ID == id {
			return true
		}
	}
	return false
}

// syncLinkState keeps what the Timeline and the Command_Palette read from the
// state: which session identifiers are links, and whether `View media` can run.
func (m *Model) syncLinkState() {
	list := m.st.SessionList
	sig := linkSig{n: len(list)}
	if len(list) > 0 {
		sig.first, sig.last = list[0].ID, list[len(list)-1].ID
	}
	if sig != linkSigSeen {
		linkSigSeen = sig
		ids := make(map[string]bool, len(list))
		for _, s := range list {
			ids[s.ID] = true
		}
		timeline.SetSessionKnown(func(id string) bool { return ids[id] })
	}
	has := m.st.Route.Kind == store.RouteSession && dialogs.HasMedia(m.st, m.st.Route.SessionID)
	keys.SetDisabled(keys.ActViewMedia, !has)
}

// linkSig is a cheap signature of the session list: its length and its ends.
type linkSig struct {
	n           int
	first, last string
}

var linkSigSeen = linkSig{n: -1}

// viewMedia opens the Media_Gallery of the active session.
func viewMedia(m *Model, env Env, _ keys.Action) Outcome {
	toast := func(text string) Outcome {
		return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastInfo, Text: text, At: env.Now.UnixMilli()}}}
	}
	if m.st.Route.Kind != store.RouteSession {
		return toast("Open a session to view its media")
	}
	id := m.st.Route.SessionID
	ss := m.st.Sessions[id]
	if ss == nil || ss.Loading != store.LoadLoaded {
		out := toast("Loading the messages of this session")
		out.Effects = []store.Effect{store.NewEffect(store.EffLoadMessages, "session_id", id)}
		return out
	}
	if !dialogs.HasMedia(m.st, id) {
		return toast(dialogs.GalleryEmpty)
	}
	return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindGallery, Args: map[string]string{"session_id": id}}}}}
}
