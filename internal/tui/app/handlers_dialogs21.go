package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// This file wires the dialogs of task 22.6 (Requirement 21.13 to 21.15, 21.51
// to 21.53 and 21.60 to 21.79) into the root. The dialogs live in
// views/dialogs, which cannot import this package, so they report their
// choices as messages and ask for Core calls as effects; both are handled here.

// Effect kind and message of the dialogs that only the root can finish.
const (
	// EffSkillActivate21 activates a skill in a session. Args: session_id, name.
	EffSkillActivate21 store.EffectKind = "dlg21_skill_activate"
)

// forkRestore puts the text of the forked user message into the Composer after
// the forked session opened.
type forkRestore struct{ Text string }

// Dialogs21API is the part of *api.Client the effects of the dialogs use.
type Dialogs21API interface {
	AllSessions(ctx context.Context) ([]wire.SessionInfo, error)
	Projects(ctx context.Context) ([]api.Project, error)
	Skills(ctx context.Context) ([]api.SkillInfo, error)
	MCPConnectStatus(ctx context.Context, name string) (api.MCPStatus, error)
	MCPDisconnectStatus(ctx context.Context, name string) (api.MCPStatus, error)
	ActivateSkill(ctx context.Context, sessionID, name string) error
	Fork(ctx context.Context, sessionID, messageID string) (wire.SessionInfo, error)
	Export(ctx context.Context, sessionID string) (api.SessionExport, error)
	Worktrees(ctx context.Context, projectID string) ([]api.Worktree, error)
	CreateWorktree(ctx context.Context, in api.WorktreeCreate) error
	RemoveWorktree(ctx context.Context, directory, projectID string, force bool) error
	SetSessionDirectory(ctx context.Context, sessionID, directory string) (wire.SessionInfo, error)
	ShellRecord(ctx context.Context, id string) (api.ShellRecord, error)
	ShellOutputFrom(ctx context.Context, id string, cursor int64, limit int) (api.ShellOutputPage, error)
}

var _ Dialogs21API = (*api.Client)(nil)

// ---- registration ----

func init() {
	open := func(kind store.DialogKind, needSession bool) Handler {
		return func(m *Model, env Env, _ keys.Action) Outcome {
			m.ensureEffects21()
			args := map[string]string{}
			if env.State.Route.Kind == store.RouteSession {
				args["session_id"] = env.State.Route.SessionID
			} else if needSession {
				return toast21(m, store.ToastInfo, "Open a session first.")
			}
			return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: kind, Args: args}}}}
		}
	}
	RegisterHandlers(map[keys.Action]Handler{
		keys.ActOpenRecent:     open(dialogs.KindOpen, false),
		keys.ActSkillPicker:    open(dialogs.KindSkills, false),
		keys.ActForkDialog:     open(dialogs.KindFork, true),
		keys.ActExport:         open(dialogs.KindExportOptions, true),
		keys.ActWorkspaces:     open(dialogs.KindWorkspaces, false),
		keys.ActWorktreeCreate: open(dialogs.KindWorktreeName, false),
		keys.ActVariantCycle:   variantCycle,
		keys.ActVariantList:    variantList,
	})
	RegisterMsgHandler("dialogs21", 50, dialogs21Message)
}

func toast21(m *Model, level store.ToastLevel, text string) Outcome {
	return Outcome{Msgs: []any{store.ToastShown{Level: level, Text: text, At: m.nowMS()}}}
}

// variantCycle selects the next reasoning level of the current model: default,
// then each level in Core order, then default again (Requirement 21.51).
func variantCycle(m *Model, env Env, _ keys.Action) Outcome {
	entry, name, _ := dialogs.CurrentModel(env.State)
	levels := dialogs.VariantLevels(entry)
	if len(levels) == 0 {
		return toast21(m, store.ToastInfo, "No variants for "+name)
	}
	return applyVariant(m, dialogs.NextVariant(levels, m.st.Selection.Effort))
}

// variantList opens the `Select variant` dialog (Requirement 21.52).
func variantList(m *Model, env Env, _ keys.Action) Outcome {
	entry, name, _ := dialogs.CurrentModel(env.State)
	if len(dialogs.VariantLevels(entry)) == 0 {
		return toast21(m, store.ToastInfo, "No variants for "+name)
	}
	return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindVariant}}}}
}

// applyVariant sets the level the next prompt is sent with; the Composer footer
// reads the selection, so it shows the new level at once.
func applyVariant(m *Model, effort string) Outcome {
	m.st.Selection.Effort = effort
	return toast21(m, store.ToastInfo, "Variant: "+dialogs.VariantLabel(effort))
}

// dialogs21Message handles the results the dialogs of task 22.6 report.
func dialogs21Message(m *Model, _ Env, msg any) (Outcome, bool) {
	m.ensureEffects21()
	switch v := msg.(type) {
	case dialogs.OpenPicked:
		if v.ProjectID != "" {
			return Outcome{Msgs: []any{SwitchProject{ID: v.ProjectID}, store.Navigate{Route: store.Route{Kind: store.RouteHome}}}}, true
		}
		var out []any
		if v.Session.ID != "" && m.st.Sessions[v.SessionID] == nil {
			out = append(out, store.SessionCreated{Data: wire.SessionData{Session: v.Session}})
		}
		out = append(out, store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: v.SessionID}})
		return Outcome{Msgs: out}, true
	case dialogs.VariantChosen:
		return applyVariant(m, v.Effort), true
	case dialogs.SkillChosen:
		if v.SessionID == "" || m.st.Route.Kind != store.RouteSession {
			// No session is open: the Core is not called (Requirement 21.66).
			m.comp.SetText(v.InsertText())
			return Outcome{}, true
		}
		return Outcome{Effects: []store.Effect{store.NewEffect(EffSkillActivate21, "session_id", v.SessionID, "name", v.Name)}}, true
	case forkRestore:
		m.comp.SetText(v.Text)
		return Outcome{}, true
	case dialogs.ExportFinished:
		args := map[string]string{"path": v.Path, "size": strconv.Itoa(v.Size), "error": v.Err}
		return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindExportResult, Args: args}}}}, true
	}
	return Outcome{}, false
}

// ---- effects ----

// RegisterDialogEffects21 adds the effect handlers of the dialogs of task 22.6
// to r.Custom. When the launcher does not call it, the root installs the same
// handlers around its runner on the first message, provided the runner's API is
// a *api.Client (or any Dialogs21API).
func RegisterDialogEffects21(r *Runner, a Dialogs21API) {
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	fx := &fx21{api: a, now: r.now}
	for k, f := range fx.table() {
		r.Custom[k] = f
	}
}

// runner21 runs the effects of the dialogs and passes the others on.
type runner21 struct {
	next  EffectRunner
	table map[store.EffectKind]func(context.Context, store.Effect) []any
}

func (r *runner21) Run(ctx context.Context, e store.Effect) []any {
	if f, ok := r.table[e.Kind]; ok {
		return f(ctx, e)
	}
	return r.next.Run(ctx, e)
}

// ensureEffects21 wraps the runner of the model so that it runs the effects of
// the dialogs. It does nothing when they are registered already or the runner
// has no Dialogs21API.
func (m *Model) ensureEffects21() {
	if _, ok := m.runner.(*runner21); ok {
		return
	}
	r, ok := m.runner.(*Runner)
	if !ok {
		return
	}
	if _, has := r.Custom[dialogs.EffOpenLoad]; has {
		return
	}
	a, ok := r.API.(Dialogs21API)
	if !ok {
		return
	}
	m.runner = &runner21{next: r, table: (&fx21{api: a, now: r.now}).table()}
}

type fx21 struct {
	api Dialogs21API
	now func() int64
	// dir is the export directory; empty uses <data dir>/tui/export.
	dir string
}

func (f *fx21) table() map[store.EffectKind]func(context.Context, store.Effect) []any {
	return map[store.EffectKind]func(context.Context, store.Effect) []any{
		dialogs.EffOpenLoad:         f.openLoad,
		dialogs.EffMCPToggle:        f.mcpToggle,
		dialogs.EffSkillsLoad:       f.skillsLoad,
		EffSkillActivate21:          f.skillActivate,
		dialogs.EffFork:             f.fork,
		dialogs.EffShellPoll:        f.shellPoll,
		dialogs.EffExport:           f.export,
		dialogs.EffWorktreesLoad:    f.worktreesLoad,
		dialogs.EffWorktreeCreate:   f.worktreeCreate,
		dialogs.EffWorktreeRemove:   f.worktreeRemove,
		dialogs.EffSessionDirectory: f.sessionDir,
	}
}

func (f *fx21) toast(level store.ToastLevel, text string) store.ToastShown {
	return store.ToastShown{Level: level, Text: store.ErrorToastText(dialogs.Redact(text)), At: f.now()}
}

// coreMessage is the message of a Core error, without the status suffix.
func coreMessage(err error) string {
	var ae *api.APIError
	if errors.As(err, &ae) && ae.Message != "" {
		return ae.Message
	}
	return err.Error()
}

func (f *fx21) openLoad(ctx context.Context, _ store.Effect) []any {
	var res dialogs.OpenLoaded
	sessions, err := f.api.AllSessions(ctx)
	if err != nil {
		res.SessionsErr = coreMessage(err)
	}
	res.Sessions = sessions
	projects, err := f.api.Projects(ctx)
	if err != nil {
		res.ProjectsErr = coreMessage(err)
	}
	for _, p := range projects {
		res.Projects = append(res.Projects, dialogs.OpenProject{ID: p.ID, Name: p.Name, Root: p.Root,
			Updated: max(p.LastUsed, p.TimeCreated), Missing: p.Missing})
	}
	return []any{res}
}

func toMCPServer(s api.MCPStatus) dialogs.MCPServer {
	return dialogs.MCPServer{Name: s.Name, Status: s.Status, Tools: s.Tools, Error: s.Error, Auth: s.Auth}
}

func (f *fx21) mcpToggle(ctx context.Context, e store.Effect) []any {
	name := e.Args["name"]
	var st api.MCPStatus
	var err error
	if e.Args["op"] == dialogs.MCPOpDisconnect {
		st, err = f.api.MCPDisconnectStatus(ctx, name)
	} else {
		st, err = f.api.MCPConnectStatus(ctx, name)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return []any{dialogs.MCPToggled{Name: name, Err: coreMessage(err)}}
	}
	if st.Name == "" {
		st.Name = name
	}
	return []any{dialogs.MCPToggled{Name: name, Server: toMCPServer(st)}}
}

func (f *fx21) skillsLoad(ctx context.Context, _ store.Effect) []any {
	list, err := f.api.Skills(ctx)
	if err != nil {
		return []any{dialogs.SkillsLoaded{Err: coreMessage(err)}}
	}
	var rows []dialogs.SkillRow
	for _, s := range list {
		if !s.Enabled {
			continue
		}
		scope := s.Source
		if s.Plugin != "" {
			scope = s.Plugin
		}
		rows = append(rows, dialogs.SkillRow{Name: s.Name, Description: s.Description, Scope: scope})
	}
	return []any{dialogs.SkillsLoaded{Skills: rows}}
}

func (f *fx21) skillActivate(ctx context.Context, e store.Effect) []any {
	if err := f.api.ActivateSkill(ctx, e.Args["session_id"], e.Args["name"]); err != nil {
		return []any{f.toast(store.ToastError, "Could not activate the skill "+e.Args["name"]+": "+coreMessage(err))}
	}
	return []any{f.toast(store.ToastSuccess, "Skill "+e.Args["name"]+" activated")}
}

// fork forks the session, opens the fork and restores the text of the selected
// user message into its Composer (Requirement 21.68).
func (f *fx21) fork(ctx context.Context, e store.Effect) []any {
	info, err := f.api.Fork(ctx, e.Args["session_id"], e.Args["message_id"])
	if err != nil {
		return []any{f.toast(store.ToastError, coreMessage(err))}
	}
	out := []any{
		store.SessionCreated{Data: wire.SessionData{Session: info}},
		store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: info.ID}},
	}
	if t := e.Args["text"]; t != "" {
		out = append(out, forkRestore{Text: t})
	}
	return append(out, f.toast(store.ToastSuccess, "Forked session"))
}

func (f *fx21) sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// shellPoll reads a shell: the first read takes the last 64 KiB, later reads
// take what is new since the cursor (Requirements 21.70, 21.71).
func (f *fx21) shellPoll(ctx context.Context, e store.Effect) []any {
	id := e.Args["id"]
	if !f.sleep(ctx, time.Duration(atoi(e.Args["delay_ms"], 0))*time.Millisecond) {
		return nil
	}
	first := e.Args["cursor"] == ""
	res := dialogs.ShellPolled{ID: id, First: first}
	rec, err := f.api.ShellRecord(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		res.Err = coreMessage(err)
		return []any{res}
	}
	var cursor int64
	if first {
		if rec.Size > dialogs.ShellOutputLimit {
			cursor = rec.Size - dialogs.ShellOutputLimit
			res.Omitted = true
		}
	} else {
		cursor, _ = strconv.ParseInt(e.Args["cursor"], 10, 64)
	}
	page, err := f.api.ShellOutputFrom(ctx, id, cursor, 256*1024)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		res.Err = coreMessage(err)
		return []any{res}
	}
	res.Command, res.Status, res.ExitCode = rec.Command, rec.Status, rec.ExitCode
	res.Output, res.Cursor = strings.ToValidUTF8(page.Output, ""), page.Cursor
	if page.Truncated && first {
		res.Omitted = true
	}
	// A shell that ended after the record was read may still have output the
	// page did not include: a running record is read again next time.
	return []any{res}
}

// exportDir is the TUI export directory.
func (f *fx21) exportDir() (string, error) {
	dir := f.dir
	if dir == "" {
		base := statefiles.DefaultDataDir()
		if base == "" {
			return "", errors.New("the data directory is unknown")
		}
		dir = filepath.Join(base, "tui", "export")
	}
	return dir, os.MkdirAll(dir, 0o700)
}

// export reads the session export, renders it with the options and writes the
// file (Requirements 21.74, 21.75).
func (f *fx21) export(ctx context.Context, e store.Effect) []any {
	id := e.Args["session_id"]
	opts := dialogs.ExportOptions{Format: e.Args["format"], Thinking: e.Args["thinking"] == "1",
		ToolDetail: e.Args["tools"] == "1", Timestamps: e.Args["timestamps"] == "1"}.Normalize()
	ex, err := f.api.Export(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return []any{dialogs.ExportFinished{Err: coreMessage(err)}}
	}
	data := dialogs.ExportData{Version: ex.Version, Session: ex.Session, Stats: ex.Stats}
	for _, raw := range ex.Messages {
		var m wire.MessageWithParts
		if json.Unmarshal(raw, &m) == nil {
			data.Messages = append(data.Messages, m)
		}
	}
	body := dialogs.ExportRender(data, opts)
	dir, err := f.exportDir()
	if err != nil {
		return []any{dialogs.ExportFinished{Err: err.Error()}}
	}
	path, err := writeNewFile(dir, "bellu-session-"+safeName(id), opts.Ext(), body)
	if err != nil {
		return []any{dialogs.ExportFinished{Err: err.Error()}}
	}
	return []any{dialogs.ExportFinished{Path: path, Size: len(body)}}
}

func (f *fx21) worktreesLoad(ctx context.Context, e store.Effect) []any {
	list, err := f.api.Worktrees(ctx, e.Args["project_id"])
	if err != nil {
		return []any{dialogs.WorktreesLoaded{Err: coreMessage(err)}}
	}
	rows := make([]dialogs.WorktreeRow, 0, len(list))
	for _, w := range list {
		rows = append(rows, dialogs.WorktreeRow{Directory: w.Directory, Branch: w.Branch, Head: w.Head})
	}
	return []any{dialogs.WorktreesLoaded{Items: rows}}
}

func (f *fx21) worktreeCreate(ctx context.Context, e store.Effect) []any {
	branch := e.Args["branch"]
	err := f.api.CreateWorktree(ctx, api.WorktreeCreate{Branch: branch, ProjectID: e.Args["project_id"], SessionID: e.Args["session_id"]})
	if err != nil {
		return []any{dialogs.WorktreeCreated{Branch: branch, Err: coreMessage(err)},
			f.toast(store.ToastError, "Could not create the worktree: "+coreMessage(err))}
	}
	out := []any{dialogs.WorktreeCreated{Branch: branch}, f.toast(store.ToastSuccess, "Created worktree "+branch)}
	if id := e.Args["session_id"]; id != "" {
		// The Core switched the session to the new worktree; read the record.
		if st, ok := f.api.(interface {
			Session(ctx context.Context, id string) (wire.SessionInfo, error)
		}); ok {
			if info, err := st.Session(ctx, id); err == nil {
				out = append(out, store.SessionUpdated{Data: wire.SessionData{Session: info}})
			}
		}
	}
	return out
}

// worktreeRemove removes a worktree. A 409 that names uncommitted changes is
// reported as Dirty so the dialog asks a second time (Requirement 21.78).
func (f *fx21) worktreeRemove(ctx context.Context, e store.Effect) []any {
	dir := e.Args["directory"]
	force := e.Args["force"] == "1"
	err := f.api.RemoveWorktree(ctx, dir, e.Args["project_id"], force)
	if err == nil {
		return []any{dialogs.WorktreeRemoved{Directory: dir}, f.toast(store.ToastSuccess, "Removed worktree "+dir)}
	}
	var ae *api.APIError
	if !force && errors.As(err, &ae) && ae.Status == 409 && strings.Contains(strings.ToLower(ae.Message), "uncommitted") {
		return []any{dialogs.WorktreeRemoved{Directory: dir, Dirty: true, Changes: ae.Message}}
	}
	return []any{dialogs.WorktreeRemoved{Directory: dir, Err: coreMessage(err)},
		f.toast(store.ToastError, "Could not remove the worktree: "+coreMessage(err))}
}

func (f *fx21) sessionDir(ctx context.Context, e store.Effect) []any {
	info, err := f.api.SetSessionDirectory(ctx, e.Args["session_id"], e.Args["directory"])
	if err != nil {
		return []any{f.toast(store.ToastError, "Could not switch the folder: "+coreMessage(err))}
	}
	return []any{store.SessionUpdated{Data: wire.SessionData{Session: info}},
		f.toast(store.ToastSuccess, "Working in "+e.Args["directory"])}
}
