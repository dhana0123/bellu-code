package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindWorkDirMenu is the dialog kind of the working-directory menu (Requirement
// 22.63). Argument: session_id (the active session when omitted).
const KindWorkDirMenu store.DialogKind = "workdir_menu"

// WorkDirMove is the id of the item `Move session`.
const WorkDirMove = "move"

// projectFolderID is the id of the project folder row of the move list; the
// Core takes an empty directory for it (Requirement 22.64).
const projectFolderID = "\x00project"

// WsMovePick is the result value of the move list: the folder to move the
// session to. Directory is empty for the project folder.
type WsMovePick struct {
	SessionID string
	Directory string
}

// ProjectPath returns the project folder of a session: the `path` of its
// project, or "" when the project is not loaded.
func ProjectPath(st store.State, sessionID string) string {
	ss := st.Sessions[sessionID]
	if ss == nil {
		return ""
	}
	for _, p := range st.Projects {
		if p.ID == ss.Meta.ProjectID {
			return p.Path
		}
	}
	return ""
}

// WorkDir returns the folder the session works in: its worktree, else the
// project folder.
func WorkDir(st store.State, sessionID string) string {
	if ss := st.Sessions[sessionID]; ss != nil && ss.Meta.Directory != "" {
		return ss.Meta.Directory
	}
	return ProjectPath(st, sessionID)
}

// WorkDirMenu is the menu of the working directory: `Copy path`, `Reveal folder`
// where Path_Menu allows it and `Move session` where the project has at least
// one worktree. `Move session` shows the worktrees and the project folder.
type WorkDirMenu struct {
	emitter
	sty     style
	env     PathEnv
	session string
	project string
	path    string // the folder the session works in
	atRoot  bool   // the session works in the project folder
	trees   []WorktreeRow
	menu    *Select
	pick    *Select // non-nil while the move list is shown
}

// NewWorkDirMenu creates the menu and asks the app for the worktrees.
func NewWorkDirMenu(st store.State, sessionID string, env PathEnv) *WorkDirMenu {
	d := &WorkDirMenu{sty: styleOf(st), env: env, session: sessionID}
	if ss := st.Sessions[sessionID]; ss != nil {
		d.project = ss.Meta.ProjectID
		d.atRoot = ss.Meta.Directory == ""
	}
	d.path = WorkDir(st, sessionID)
	d.rebuild()
	d.effect(EffWorktreesLoad, "project_id", d.project)
	return d
}

// Path returns the folder the menu acts on.
func (d *WorkDirMenu) Path() string { return d.path }

// Items returns the items of the menu.
func (d *WorkDirMenu) Items() []Item { return d.menu.Items }

// MoveItems returns the rows of the move list, nil while it is not shown.
func (d *WorkDirMenu) MoveItems() []Item {
	if d.pick == nil {
		return nil
	}
	return d.pick.Items
}

func (d *WorkDirMenu) title() string {
	if d.path == "" {
		return "Working directory"
	}
	return "Working directory: " + d.path
}

func (d *WorkDirMenu) rebuild() {
	var items []Item
	if d.path != "" {
		items = PathMenuItems(d.path, d.env)
	}
	if len(d.trees) > 0 {
		items = append(items, Item{ID: WorkDirMove, Title: "Move session"})
	}
	if d.menu == nil {
		d.menu = NewSelect(d.title(), items)
		d.menu.Empty = "Loading…"
		return
	}
	cur := d.menu.Cursor()
	d.menu.Items = items
	d.menu.SetFilter(d.menu.Filter())
	d.menu.SetCursor(cur)
}

func (d *WorkDirMenu) moveRows() []Item {
	here := func(dir string) string {
		if dir == "" && d.atRoot || dir != "" && !d.atRoot && sameDir(dir, d.path) {
			return "current"
		}
		return ""
	}
	items := []Item{{ID: projectFolderID, Title: "Project folder", Hint: here("")}}
	for _, t := range d.trees {
		name := t.Branch
		if name == "" {
			name = "(detached)"
		}
		items = append(items, Item{ID: t.Directory, Title: name + "  " + t.Directory, Hint: here(t.Directory)})
	}
	return items
}

// Update implements Updater.
func (d *WorkDirMenu) Update(msg any) Result {
	if v, ok := msg.(WorktreesLoaded); ok && v.Err == "" {
		d.trees = v.Items
		d.rebuild()
		if d.pick != nil {
			d.pick = NewSelect("Move session", d.moveRows())
		}
	}
	return Result{}
}

func (d *WorkDirMenu) wrap(r Result) Result {
	if !r.Done {
		return r
	}
	if d.pick != nil {
		if !r.Accepted {
			d.pick = nil // back to the menu
			return Result{}
		}
		dir, _ := r.Value.(string)
		if dir == projectFolderID {
			dir = ""
		}
		if sel := d.pickedCurrent(dir); sel {
			d.toast(store.ToastInfo, "The session already works there")
			return Result{Done: true}
		}
		return Result{Done: true, Accepted: true, Value: WsMovePick{SessionID: d.session, Directory: dir}}
	}
	if !r.Accepted {
		return r
	}
	switch r.Value {
	case PathCopy:
		d.effect(EffCopyPath, "path", d.path)
	case PathReveal:
		d.effect(EffOpenPath, "path", d.path)
	case WorkDirMove:
		d.pick = NewSelect("Move session", d.moveRows())
		return Result{}
	}
	return Result{Done: true, Accepted: true, Value: r.Value}
}

func (d *WorkDirMenu) pickedCurrent(dir string) bool {
	if dir == "" {
		return d.atRoot
	}
	return !d.atRoot && sameDir(dir, d.path)
}

func (d *WorkDirMenu) active() *Select {
	if d.pick != nil {
		return d.pick
	}
	return d.menu
}

// Key implements Dialog.
func (d *WorkDirMenu) Key(k Key) Result { return d.wrap(d.active().Key(k)) }

// Mouse implements MouseHandler.
func (d *WorkDirMenu) Mouse(ev Mouse) Result { return d.wrap(d.active().Mouse(ev)) }

// Render implements Dialog.
func (d *WorkDirMenu) Render(w, h int) []string {
	rows := d.active().Render(w, h)
	if d.pick == nil && len(rows) > 0 {
		rows[0] = fit(d.sty.paint(tokPrimary, d.title()), w)
	}
	if d.pick != nil && len(rows) > 0 {
		rows[0] = fit(d.sty.paint(tokPrimary, "Move session"), w)
	}
	return rows
}

func init() {
	Register(KindWorkDirMenu, func(env Env, d store.DialogState) *Entry {
		sid := d.Args["session_id"]
		if sid == "" {
			sid = env.State.Route.SessionID
		}
		if sid == "" {
			return nil
		}
		return &Entry{Dialog: NewWorkDirMenu(env.State, sid, PathEnv{}), Done: func(_ Env, r Result) Followup {
			p, ok := r.Value.(WsMovePick)
			if !ok || !r.Accepted || strings.TrimSpace(p.SessionID) == "" {
				return Followup{}
			}
			return Followup{Effects: []store.Effect{store.NewEffect(EffWsCheck,
				"op", WsOpSession, "session_id", p.SessionID, "directory", p.Directory)}}
		}}
	})
}
