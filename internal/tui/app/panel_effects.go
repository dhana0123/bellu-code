package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// PanelCallTimeout bounds one Core request of a panel.
const PanelCallTimeout = 10 * time.Second

// NoSessionForPanel is shown when a panel is opened outside a session.
const NoSessionForPanel = "Open a session first: panels show the data of one session."

// Each panel opens from its palette action and shortcut at the root, like the
// other dialogs, and reads the session from the route.
func init() {
	for a, kind := range map[keys.Action]store.DialogKind{
		keys.ActPanelChanges:   panels.KindChanges,
		keys.ActPanelFiles:     panels.KindFiles,
		keys.ActPanelContext:   panels.KindContext,
		keys.ActPanelTasks:     panels.KindTasks,
		keys.ActPanelQueue:     panels.KindQueue,
		keys.ActPanelWorktrees: panels.KindWorktrees,
		keys.ActPanelSchedules: panels.KindSchedules,
		keys.ActPanelArtifacts: panels.KindArtifacts,
		keys.ActPanelTerminal:  panels.KindTerminal,
	} {
		rootDialogs[a] = kind
	}
}

// Panels configures RegisterPanels.
type Panels struct {
	// Profile styles the diff view; the zero value loads the Bellu theme in dark
	// mode, or no color when NO_COLOR is set.
	Profile theme.Profile
}

var terminalSeq atomic.Int64

// RegisterPanels registers the dialog factories of the panels. The effects
// they use are registered by RegisterPanelEffects.
func RegisterPanels(reg *Registry, opt Panels) {
	prof := opt.Profile
	if prof.Theme == nil && !prof.NoColor {
		if th, err := theme.Bellu(); err == nil {
			prof = theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
		} else {
			prof.NoColor = true
		}
	}
	if theme.NoColor(os.Getenv) {
		prof.NoColor = true
	}
	list := func(build func(session, project string, p theme.Profile) dialogs.Dialog) DialogFactory {
		return func(env Env, _ store.DialogState) *DialogEntry {
			if env.State.Route.Kind != store.RouteSession {
				return &DialogEntry{Dialog: dialogs.NewViewer("Panel", NoSessionForPanel)}
			}
			id := env.State.Route.SessionID
			p := prof
			if c := env.State.Theme.Colors; c != nil && !p.NoColor {
				p.Theme = c
			}
			if env.State.Theme.Mode == "light" && p.Theme != nil {
				p.Mode = theme.Light
			}
			project := ""
			if ss := env.State.Sessions[id]; ss != nil {
				project = ss.Meta.ProjectID
			}
			d := build(id, project, p)
			if w, ok := d.(interface{ SetDiffWrap(bool) }); ok {
				w.SetDiffWrap(env.State.Prefs.Bool("diff_wrap"))
			}
			return &DialogEntry{Dialog: d}
		}
	}
	reg.Dialog(panels.KindChanges, list(func(s, _ string, p theme.Profile) dialogs.Dialog { return panels.NewChanges(s, p) }))
	reg.Dialog(panels.KindFiles, list(func(s, _ string, p theme.Profile) dialogs.Dialog { return panels.NewFiles(s, p) }))
	reg.Dialog(panels.KindContext, list(func(s, _ string, p theme.Profile) dialogs.Dialog { return panels.NewContext(s, p) }))
	reg.Dialog(panels.KindTasks, list(func(s, _ string, p theme.Profile) dialogs.Dialog { return panels.NewTasks(s, p) }))
	reg.Dialog(panels.KindQueue, list(func(s, _ string, p theme.Profile) dialogs.Dialog { return panels.NewQueueManage(s, p) }))
	reg.Dialog(panels.KindWorktrees, list(func(s, proj string, p theme.Profile) dialogs.Dialog { return panels.NewWorktrees(s, proj, p) }))
	reg.Dialog(panels.KindSchedules, list(func(s, _ string, p theme.Profile) dialogs.Dialog { return panels.NewSchedules(s, p) }))
	reg.Dialog(panels.KindArtifacts, list(func(s, _ string, p theme.Profile) dialogs.Dialog { return panels.NewArtifacts(s, p) }))
	hub := panels.NewTermHub()
	termHubs.Store(reg, hub)
	reg.Dialog(panels.KindTerminal, func(env Env, _ store.DialogState) *DialogEntry {
		if env.State.Route.Kind != store.RouteSession {
			return &DialogEntry{Dialog: dialogs.NewViewer("Panel", NoSessionForPanel)}
		}
		id := env.State.Route.SessionID
		lay := ComputeLayout(env.State.Size.Width, env.State.Size.Height, true, 0)
		cols, rows := max(lay.Dialog.W-4, 1), max(lay.Dialog.H-4, 1)
		base := id + "@" + strconv.FormatInt(terminalSeq.Add(1), 10)
		tm := panels.NewTerminalIn(hub, base, id, cols, rows, env.Keys.Display(keys.ActTerminalClose))
		p := prof
		if c := env.State.Theme.Colors; c != nil && !p.NoColor {
			p.Theme = c
		}
		if env.State.Theme.Mode == "light" && p.Theme != nil {
			p.Mode = theme.Light
		}
		tm.SetProfile(p)
		tm.SetKeys(panels.TermKeys{
			Hide: env.Keys.Display(keys.ActTerminalHide), Full: env.Keys.Display(keys.ActTerminalFullscreen),
			Select: env.Keys.Display(keys.ActTerminalSelect), New: env.Keys.Display(keys.ActTerminalNew),
			Tabs: env.Keys.Display(keys.ActTerminalTabs),
		})
		return &DialogEntry{Dialog: tm}
	})
}

// PanelAPI is the part of *api.Client the panel effects use. *api.Client
// satisfies it; tests pass a fake.
type PanelAPI interface {
	Diff(ctx context.Context, sessionID string, patches bool) ([]wire.FileChange, error)
	Tree(ctx context.Context, sessionID, path string) (api.TreeListing, error)
	File(ctx context.Context, sessionID, path string) (api.FileContent, error)
	Context(ctx context.Context, sessionID string) (api.ContextUsage, error)
	Stats(ctx context.Context, sessionID string) (api.SessionStats, error)
	Background(ctx context.Context, sessionID string) ([]api.BackgroundChild, error)
	Shells(ctx context.Context) ([]api.ShellInfo, error)
	Inbox(ctx context.Context, sessionID string) ([]api.InboxItem, error)
	Worktrees(ctx context.Context, projectID string) ([]api.Worktree, error)
	Schedules(ctx context.Context, sessionID string) ([]api.Schedule, error)
	Artifacts(ctx context.Context, sessionID string) ([]api.Artifact, error)
	ArtifactPreview(ctx context.Context, id string) (api.ArtifactPreview, error)
}

var _ PanelAPI = (*api.Client)(nil)

// TermConn is the WebSocket of a terminal. *websocket.Conn satisfies it.
type TermConn interface {
	ReadMessage() (int, []byte, error)
	WriteMessage(messageType int, data []byte) error
	Close() error
}

// TerminalDialer opens the terminal WebSocket of a session.
type TerminalDialer func(ctx context.Context, sessionID string, cols, rows int) (TermConn, error)

// DialTerminal returns the dialer that uses the Core client.
func DialTerminal(c *api.Client) TerminalDialer {
	return func(ctx context.Context, sessionID string, cols, rows int) (TermConn, error) {
		conn, err := c.Terminal(ctx, sessionID, cols, rows)
		if err != nil {
			return nil, err
		}
		return conn, nil
	}
}

// PanelEffects runs the effects of the panels.
type PanelEffects struct {
	API PanelAPI
	// Dial opens the terminal WebSocket; nil makes the terminal panel report
	// that no terminal is available.
	Dial TerminalDialer

	mu      sync.Mutex
	conns   map[string]*termEntry
	closing map[string]bool
}

type termEntry struct {
	conn   TermConn
	wmu    sync.Mutex
	closed atomic.Bool
}

// RegisterPanelEffects adds the handlers of e to r.Custom.
func RegisterPanelEffects(r *Runner, e *PanelEffects) {
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	r.Custom[panels.EffLoad] = e.load
	r.Custom[panels.EffTermAttach] = e.attach
	r.Custom[panels.EffTermRead] = e.read
	r.Custom[panels.EffTermWrite] = e.write
	r.Custom[panels.EffTermResize] = e.resize
	r.Custom[panels.EffTermClose] = e.close
	r.Custom[panels.EffShellKill] = e.shellKill
	registerQueueEffects(r, e)
}

// ---- load ----

func (e *PanelEffects) load(ctx context.Context, eff store.Effect) []any {
	a := eff.Args
	kind, sid, req := store.DialogKind(a["panel"]), a["session_id"], a["req"]
	cctx, cancel := context.WithTimeout(ctx, PanelCallTimeout)
	defer cancel()
	data, err := e.fetch(cctx, kind, sid, a["project_id"], req)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return []any{panels.Failed{Panel: kind, SessionID: sid, Req: req, Err: dialogs.Redact(err.Error()), Request: api.RequestLine(err)}}
	}
	return []any{panels.Loaded{Panel: kind, SessionID: sid, Req: req, Data: data}}
}

func (e *PanelEffects) fetch(ctx context.Context, kind store.DialogKind, sid, project, req string) (any, error) {
	switch kind {
	case panels.KindChanges:
		return e.API.Diff(ctx, sid, true)
	case panels.KindFiles:
		if p, ok := strings.CutPrefix(req, "file:"); ok {
			return e.API.File(ctx, sid, p)
		}
		return e.API.Tree(ctx, sid, strings.TrimPrefix(req, "tree:"))
	case panels.KindContext:
		usage, err := e.API.Context(ctx, sid)
		if err != nil {
			return nil, err
		}
		out := panels.ContextData{Usage: usage}
		if st, err := e.API.Stats(ctx, sid); err != nil {
			out.StatsErr = dialogs.Redact(err.Error())
		} else {
			out.Stats = &st
		}
		return out, nil
	case panels.KindTasks:
		children, err := e.API.Background(ctx, sid)
		if err != nil {
			return nil, err
		}
		out := panels.TasksData{Children: children}
		if shells, err := e.API.Shells(ctx); err != nil {
			out.ShellsErr = dialogs.Redact(err.Error())
		} else {
			out.Shells = shells
		}
		return out, nil
	case panels.KindQueue:
		return e.API.Inbox(ctx, sid)
	case panels.KindWorktrees:
		return e.API.Worktrees(ctx, project)
	case panels.KindSchedules:
		return e.API.Schedules(ctx, sid)
	case panels.KindArtifacts:
		if id, ok := strings.CutPrefix(req, "preview:"); ok {
			return e.API.ArtifactPreview(ctx, id)
		}
		return e.API.Artifacts(ctx, sid)
	}
	return nil, errors.New("unknown panel " + string(kind))
}

// ---- terminal ----

func termMsg(id string, kind panels.TermEventKind, data []byte, err string) []any {
	return []any{panels.TermEvent{ID: id, Kind: kind, Data: data, Err: err}}
}

func (e *PanelEffects) entry(id string) *termEntry {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.conns[id]
}

func (e *PanelEffects) attach(ctx context.Context, eff store.Effect) []any {
	a := eff.Args
	id := a["term_id"]
	if e.Dial == nil {
		return termMsg(id, panels.TermFailed, nil, "no terminal is available in this build")
	}
	cctx, cancel := context.WithTimeout(ctx, PanelCallTimeout)
	defer cancel()
	conn, err := e.Dial(cctx, a["session_id"], atoiOr(a["cols"], 0), atoiOr(a["rows"], 0))
	if err != nil {
		return termMsg(id, panels.TermFailed, nil, dialogs.Redact(err.Error()))
	}
	e.mu.Lock()
	if e.closing[id] { // the panel was closed while the attach was running
		delete(e.closing, id)
		e.mu.Unlock()
		_ = conn.Close()
		return nil
	}
	if e.conns == nil {
		e.conns = map[string]*termEntry{}
	}
	e.conns[id] = &termEntry{conn: conn}
	e.mu.Unlock()
	return termMsg(id, panels.TermAttached, nil, "")
}

// read blocks until the shell wrote something, the connection ended, or the
// connection reports a read timeout.
func (e *PanelEffects) read(_ context.Context, eff store.Effect) []any {
	id := eff.Args["term_id"]
	te := e.entry(id)
	if te == nil {
		return nil
	}
	_, data, err := te.conn.ReadMessage()
	if err == nil {
		return termMsg(id, panels.TermOutput, data, "")
	}
	if te.closed.Load() {
		return nil // the panel detached; nobody waits for the answer
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return termMsg(id, panels.TermIdle, nil, "")
	}
	e.forget(id, te)
	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) || errors.Is(err, io.EOF) {
		return termMsg(id, panels.TermClosed, nil, "")
	}
	return termMsg(id, panels.TermClosed, nil, dialogs.Redact(err.Error()))
}

func (e *PanelEffects) forget(id string, te *termEntry) {
	e.mu.Lock()
	if e.conns[id] == te {
		delete(e.conns, id)
	}
	e.mu.Unlock()
	te.closed.Store(true)
	_ = te.conn.Close()
}

func (e *PanelEffects) write(_ context.Context, eff store.Effect) []any {
	id := eff.Args["term_id"]
	te := e.entry(id)
	if te == nil {
		return nil
	}
	te.wmu.Lock()
	err := te.conn.WriteMessage(websocket.BinaryMessage, []byte(eff.Args["data"]))
	te.wmu.Unlock()
	if err != nil {
		if te.closed.Load() {
			return nil
		}
		e.forget(id, te)
		return termMsg(id, panels.TermClosed, nil, dialogs.Redact(err.Error()))
	}
	return termMsg(id, panels.TermWritten, nil, "")
}

func (e *PanelEffects) resize(_ context.Context, eff store.Effect) []any {
	te := e.entry(eff.Args["term_id"])
	if te == nil {
		return nil
	}
	b, _ := json.Marshal(map[string]any{"type": "resize", "cols": atoiOr(eff.Args["cols"], 0), "rows": atoiOr(eff.Args["rows"], 0)})
	te.wmu.Lock()
	_ = te.conn.WriteMessage(websocket.TextMessage, b)
	te.wmu.Unlock()
	return nil
}

// close detaches: the connection closes, which ends the shell, and a blocked
// read returns without an answer.
func (e *PanelEffects) close(_ context.Context, eff store.Effect) []any {
	id := eff.Args["term_id"]
	e.mu.Lock()
	te := e.conns[id]
	delete(e.conns, id)
	if te == nil {
		if e.closing == nil {
			e.closing = map[string]bool{}
		}
		e.closing[id] = true // an attach may still be running
	}
	e.mu.Unlock()
	if te != nil {
		te.closed.Store(true)
		te.wmu.Lock()
		_ = te.conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "detach"))
		te.wmu.Unlock()
		_ = te.conn.Close()
	}
	return nil
}

func atoiOr(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}
