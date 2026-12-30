package app

import (
	"context"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Workspace actions of task 23.10 (Requirements 22.63 to 22.69): the
// working-directory menu from the header click and the action `Working
// directory`, `Move session` through the worktree list, the changes Dialog from
// `GET /api/session/{id}/diff`, `PATCH /api/session/{id}/directory`, the
// Draft_Move with `POST /api/worktree` and its `session_id`, and the follow-up
// `PATCH` of `tui.new_session_location`.

// EffWsInherit moves a session that was just created to the directory of the
// session it was created from (Requirement 22.69). Args: session_id, directory.
const EffWsInherit store.EffectKind = "ws22_inherit"

// Workspace22API is the part of *api.Client that the effects of this file use.
// The Runner API is asserted to it, so a fake Core can stand in.
type Workspace22API interface {
	DiffTurn(ctx context.Context, sessionID, messageID string) ([]wire.FileChange, error)
	SetSessionDirectory(ctx context.Context, sessionID, directory string) (wire.SessionInfo, error)
	CreateWorktree(ctx context.Context, in api.WorktreeCreate) error
}

var _ Workspace22API = (*api.Client)(nil)

// draftProgress holds the progress text of the Draft_Move of each session.
var draftProgress = struct {
	mu    sync.Mutex
	stage map[string]string
}{stage: map[string]string{}}

func setDraftStage(session, stage string) {
	draftProgress.mu.Lock()
	defer draftProgress.mu.Unlock()
	if stage == "" {
		delete(draftProgress.stage, session)
		return
	}
	draftProgress.stage[session] = stage
}

// DraftStage returns the progress text of the Draft_Move of a session, empty
// when none runs.
func DraftStage(session string) string {
	draftProgress.mu.Lock()
	defer draftProgress.mu.Unlock()
	return draftProgress.stage[session]
}

// inherited remembers the sessions that the follow-up PATCH was started for, so
// that the Event_Stream echo of a created session does not repeat it.
var inherited = struct {
	mu  sync.Mutex
	ids map[string]bool
}{ids: map[string]bool{}}

func markInherited(id string) bool {
	inherited.mu.Lock()
	defer inherited.mu.Unlock()
	if inherited.ids[id] {
		return false
	}
	inherited.ids[id] = true
	return true
}

func init() {
	RegisterHandlers(map[keys.Action]Handler{
		keys.ActWorkingDirectory: func(m *Model, env Env, _ keys.Action) Outcome {
			return openWorkspaceDialog(m, env, dialogs.KindWorkDirMenu)
		},
		keys.ActMoveDraft: func(m *Model, env Env, _ keys.Action) Outcome {
			return openWorkspaceDialog(m, env, dialogs.KindMoveDraft)
		},
	})
	RegisterEffect(dialogs.EffWsCheck, wsCheck)
	RegisterEffect(dialogs.EffWsMove, wsMove)
	RegisterEffect(dialogs.EffWsDraftCreate, wsDraftCreate)
	RegisterEffect(dialogs.EffWsDraftSync, wsDraftSync)
	RegisterEffect(EffWsInherit, wsInherit)
	RegisterMsgHandler("workspace22", 12, workspaceMessage)
	// The progress text of the Draft_Move sits in the last row of the body,
	// under the Composer, as long as the move runs (Requirement 22.67).
	AddStrip(StripBottom, "workspace22.draft", 30, Strip{
		Size: func(env Env, _, h int) int {
			if h > 4 && env.State.Route.Kind == store.RouteSession && DraftStage(env.State.Route.SessionID) != "" {
				return 1
			}
			return 0
		},
		Render: func(env Env, w, _ int) []string {
			text := " " + DraftStage(env.State.Route.SessionID)
			return []string{padTo(render.Truncate(PaintIn(env.State.Theme.Colors, "primary", text), w), w)}
		},
	})
}

// openWorkspaceDialog opens the working-directory menu or the Draft_Move for
// the open session.
func openWorkspaceDialog(m *Model, env Env, kind store.DialogKind) Outcome {
	if env.State.Route.Kind != store.RouteSession {
		return toast21(m, store.ToastInfo, "Open a session first.")
	}
	m.ensureEffects21() // the worktree list loads through the effect of 21.76
	return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: kind,
		Args: map[string]string{"session_id": env.State.Route.SessionID}}}}}
}

func wsToast(r *Runner, level store.ToastLevel, text string) store.Msg {
	return store.ToastShown{Level: level, Text: store.ErrorToastText(dialogs.Redact(text)), At: r.now()}
}

// wsCheck reads the changed files of the session before a move. Without
// snapshots the Core answers an empty list, so no Dialog is shown.
func wsCheck(ctx context.Context, r *Runner, e store.Effect) []any {
	res := dialogs.WsChecked{Op: e.Args["op"], SessionID: e.Args["session_id"],
		Directory: e.Args["directory"], Branch: e.Args["branch"]}
	a, ok := r.API.(interface {
		DiffTurn(ctx context.Context, sessionID, messageID string) ([]wire.FileChange, error)
	})
	if !ok {
		return []any{res}
	}
	files, err := a.DiffTurn(ctx, res.SessionID, "")
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		res.Err = coreMessage(err)
		return []any{res}
	}
	res.Files = dialogs.WsFilesOf(files)
	return []any{res}
}

// wsMove moves the session: PATCH /api/session/{id}/directory.
func wsMove(ctx context.Context, r *Runner, e store.Effect) []any {
	a, ok := r.API.(Workspace22API)
	if !ok {
		return []any{wsToast(r, store.ToastError, "Could not move the session: the Core client cannot do it")}
	}
	info, err := a.SetSessionDirectory(ctx, e.Args["session_id"], e.Args["directory"])
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return []any{wsToast(r, store.ToastError, coreMessage(err))}
	}
	return []any{store.SessionUpdated{Data: wire.SessionData{Session: info}},
		wsToast(r, store.ToastSuccess, "Session moved to "+movedTo(info.Directory, e.Args["directory"]))}
}

func movedTo(core, asked string) string {
	switch {
	case core != "":
		return core
	case asked != "":
		return asked
	}
	return "the project folder"
}

// wsDraftCreate creates the worktree with the session id, which makes the Core
// switch the session. The draft stays in the Composer: nothing here touches it.
func wsDraftCreate(ctx context.Context, r *Runner, e store.Effect) []any {
	res := dialogs.WsDraftCreated{SessionID: e.Args["session_id"], Branch: e.Args["branch"]}
	a, ok := r.API.(Workspace22API)
	if !ok {
		res.Err = "the Core client cannot create a worktree"
		return []any{res}
	}
	if err := a.CreateWorktree(ctx, api.WorktreeCreate{Branch: res.Branch, SessionID: res.SessionID}); err != nil {
		if ctx.Err() != nil {
			return []any{dialogs.WsDraftProgress{SessionID: res.SessionID}}
		}
		res.Err = coreMessage(err)
	}
	return []any{res}
}

// wsDraftSync reads the session that the Core switched, which is the second
// step of the Draft_Move.
func wsDraftSync(ctx context.Context, r *Runner, e store.Effect) []any {
	id := e.Args["session_id"]
	done := dialogs.WsDraftProgress{SessionID: id}
	rd, ok := r.API.(interface {
		Session(ctx context.Context, id string) (wire.SessionInfo, error)
	})
	if !ok {
		return []any{done, wsToast(r, store.ToastSuccess, "Created worktree "+e.Args["branch"])}
	}
	info, err := rd.Session(ctx, id)
	if err != nil {
		return []any{done, wsToast(r, store.ToastError, "Created worktree "+e.Args["branch"]+", but the session could not be read: "+coreMessage(err))}
	}
	return []any{done, store.SessionUpdated{Data: wire.SessionData{Session: info}},
		wsToast(r, store.ToastSuccess, "Session moved to "+movedTo(info.Directory, ""))}
}

// wsInherit moves a new session to the directory of the session it came from.
// When the Core refuses, the session stays in the project folder.
func wsInherit(ctx context.Context, r *Runner, e store.Effect) []any {
	a, ok := r.API.(Workspace22API)
	if !ok {
		return nil
	}
	info, err := a.SetSessionDirectory(ctx, e.Args["session_id"], e.Args["directory"])
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return []any{wsToast(r, store.ToastInfo, "The new session stays in the project folder: "+coreMessage(err))}
	}
	return []any{store.SessionUpdated{Data: wire.SessionData{Session: info}}}
}

// workspaceMessage handles the results of the effects above, the header click
// and the creation of a session.
func workspaceMessage(m *Model, _ Env, msg any) (Outcome, bool) {
	switch v := msg.(type) {
	case dialogs.WsChecked:
		return wsChecked(m, v), true
	case dialogs.WsDraftProgress:
		setDraftStage(v.SessionID, v.Stage)
		return Outcome{}, true
	case dialogs.WsDraftCreated:
		if v.Err != "" {
			setDraftStage(v.SessionID, "")
			return toast21(m, store.ToastError, store.ErrorToastText(dialogs.WsDraftFailedTitle+": "+dialogs.Redact(v.Err))), true
		}
		setDraftStage(v.SessionID, dialogs.WsStageMoving)
		return Outcome{Effects: []store.Effect{store.NewEffect(dialogs.EffWsDraftSync,
			"session_id", v.SessionID, "branch", v.Branch)}}, true
	case store.SessionCreated:
		return inheritLocation(m, v)
	case tea.MouseClickMsg:
		mm := tea.Mouse(v)
		wsPress = headerPress{set: mm.Button == tea.MouseLeft && mm.Mod == 0, x: mm.X, y: mm.Y}
	case tea.MouseReleaseMsg:
		mm := tea.Mouse(v)
		p := wsPress
		wsPress = headerPress{}
		if p.set && mm.Button == tea.MouseLeft && mm.Mod == 0 && p.x == mm.X && p.y == mm.Y {
			return m.clickWorkDir(mm.X, mm.Y)
		}
	}
	return Outcome{}, false
}

// wsChecked shows the changes Dialog or goes on with the move at once.
func wsChecked(m *Model, c dialogs.WsChecked) Outcome {
	if c.Err != "" {
		text := "Could not read the changes of the session: " + c.Err
		if c.Op == dialogs.WsOpDraft {
			text = dialogs.WsDraftFailedTitle + ": " + text
		}
		return toast21(m, store.ToastError, store.ErrorToastText(dialogs.Redact(text)))
	}
	if len(c.Files) > 0 {
		return Outcome{Msgs: []any{store.DialogOpened{Dialog: dialogs.WsChangesState(c)}}}
	}
	f := dialogs.WsRun(dialogs.WsChangesDecision{Op: c.Op, SessionID: c.SessionID, Directory: c.Directory, Branch: c.Branch})
	return Outcome{Msgs: f.Msgs, Effects: f.Effects}
}

// inheritLocation starts the follow-up PATCH of `tui.new_session_location`
// `inherit` for a session that was just created from a session working in a
// worktree (Requirement 22.69). The message is reduced here and consumed, so
// the effect can go out with it.
func inheritLocation(m *Model, v store.SessionCreated) (Outcome, bool) {
	mode := m.st.Prefs.NewSessionLocation()
	info := v.Data.Session
	if mode != prefs.NewLocationInherit || m.st.Route.Kind != store.RouteSession || info.ID == "" ||
		info.ParentID != "" || info.ForkedFrom != "" || info.Directory != "" {
		return Outcome{}, false
	}
	cur := m.st.Sessions[m.st.Route.SessionID]
	if cur == nil || cur.Meta.ID == info.ID || (cur.Meta.ProjectID != info.ProjectID && info.ProjectID != "") {
		return Outcome{}, false
	}
	dir := prefs.NewLocation(mode, dialogs.ProjectPath(m.st, cur.Meta.ID), cur.Meta.Directory)
	if dir == "" || !markInherited(info.ID) {
		return Outcome{}, false
	}
	var effs []store.Effect
	m.st, effs = store.Reduce(m.st, v)
	return Outcome{Effects: append(effs, store.NewEffect(EffWsInherit, "session_id", info.ID, "directory", dir))}, true
}

// ---- the click on the project name of the header (Requirement 22.63) ----

type headerPress struct {
	set  bool
	x, y int
}

var wsPress headerPress

// projectNameOf is the project name the Session_View header shows: the project
// name, else the last segment of the directory.
func projectNameOf(st store.State, ss *store.SessionState) string {
	if ss == nil {
		return ""
	}
	for _, p := range st.Projects {
		if p.ID == ss.Meta.ProjectID && p.Name != "" {
			return p.Name
		}
	}
	dir := strings.TrimRight(ss.Meta.Directory, "/\\")
	if i := strings.LastIndexAny(dir, "/\\"); i >= 0 {
		return dir[i+1:]
	}
	return dir
}

// headerProjectSpan returns the screen row and the cell range [x0, x1) of the
// project name in the header of the Session_View.
func (m *Model) headerProjectSpan(lay Layout) (y, x0, x1 int, ok bool) {
	if m.st.Route.Kind != store.RouteSession {
		return 0, 0, 0, false
	}
	name := projectNameOf(m.st, m.st.Sessions[m.st.Route.SessionID])
	if name == "" {
		return 0, 0, 0, false
	}
	col := -1
	for _, p := range m.screenPanes(lay) {
		if p.Pane == PaneTimeline {
			col = p.Rect.X
		}
	}
	if col < 0 {
		return 0, 0, 0, false
	}
	_, y = m.routeOrigin(lay)
	rows := m.bodyRows(lay)
	i := y - lay.Body.Y
	if i < 0 || i >= len(rows) {
		return 0, 0, 0, false
	}
	plain := render.Plain(rows[i])
	sep := " · " + name
	for from := 0; from < len(plain); {
		j := strings.Index(plain[from:], sep)
		if j < 0 {
			break
		}
		at := from + j
		x0 = render.Width(plain[:at+len(" · ")])
		if x0 >= col {
			return y, x0, x0 + render.Width(name), true
		}
		from = at + 1
	}
	return 0, 0, 0, false
}

// clickWorkDir opens the working-directory menu when the click is on the
// project name of the header.
func (m *Model) clickWorkDir(x, y int) (Outcome, bool) {
	s := m.mx.sel
	if !m.mouseEnabled() || len(m.live) > 0 || s.dragged || s.shown {
		return Outcome{}, false
	}
	if _, hit := m.toastAt(x, y); hit {
		return Outcome{}, false
	}
	hy, x0, x1, ok := m.headerProjectSpan(m.layout())
	if !ok || y != hy || x < x0 || x >= x1 {
		return Outcome{}, false
	}
	return openWorkspaceDialog(m, m.env(), dialogs.KindWorkDirMenu), true
}
