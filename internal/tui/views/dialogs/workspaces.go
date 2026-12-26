package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindWorkspaces is the dialog kind of the workspaces dialog (Requirement
// 21.76). Args: session_id (the open session when empty).
const KindWorkspaces store.DialogKind = "workspaces"

// Effects of the workspaces dialog.
const (
	// EffWorktreesLoad lists the worktrees. Args: project_id. Result: WorktreesLoaded.
	EffWorktreesLoad store.EffectKind = "dlg21_worktrees_load"
	// EffWorktreeRemove removes one. Args: directory, project_id, force ("1").
	// Result: WorktreeRemoved.
	EffWorktreeRemove store.EffectKind = "dlg21_worktree_remove"
	// EffSessionDirectory sets the folder of a session. Args: session_id,
	// directory. The result is a session update and a toast.
	EffSessionDirectory store.EffectKind = "dlg21_session_dir"
)

// Keys of the workspaces dialog.
const (
	KeyWorktreeRemove = "ctrl+d"
	KeyWorktreeAdd    = "ctrl+a"
)

// WorktreeRow is one worktree of the dialog.
type WorktreeRow struct {
	Directory string
	Branch    string
	Head      string
}

// WorktreesLoaded is the result of EffWorktreesLoad.
type WorktreesLoaded struct {
	Msg
	Items []WorktreeRow
	Err   string
}

// WorktreeRemoved is the result of EffWorktreeRemove. Dirty is set when the
// Core refused because of uncommitted changes; Changes is the Core message that
// names them.
type WorktreeRemoved struct {
	Msg
	Directory string
	Dirty     bool
	Changes   string
	Err       string
}

// WorkspacePicked is the worktree chosen to work in.
type WorkspacePicked struct {
	SessionID string
	Directory string
}

// removeStep is the state of the removal in the workspaces dialog.
type removeStep int

const (
	removeNone    removeStep = iota
	removeConfirm            // first confirmation
	removeRunning            // the Core call runs
	removeForce              // second confirmation naming the changes
)

// WorkspacesDialog lists the worktrees of the project with branch, head and
// folder, marks the one the session works in, switches the session to the
// chosen one and removes one with confirmation, asking a second time when the
// Core reports uncommitted changes (Requirements 21.76, 21.78, 21.79).
type WorkspacesDialog struct {
	emitter
	list    pickList
	sty     style
	session string
	project string
	current string
	items   []WorktreeRow
	loading bool
	err     string
	step    removeStep
	target  string // directory being removed
	changes string
}

// NewWorkspaces creates the dialog and asks the app for the worktrees.
func NewWorkspaces(st store.State, sessionID string) *WorkspacesDialog {
	d := &WorkspacesDialog{sty: styleOf(st), session: sessionID, loading: true}
	if ss := st.Sessions[sessionID]; ss != nil {
		d.current = ss.Meta.Directory
		d.project = ss.Meta.ProjectID
	}
	d.list.Empty = "No worktrees"
	d.effect(EffWorktreesLoad, "project_id", d.project)
	return d
}

func shortHead(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

func (d *WorkspacesDialog) rebuild() {
	rows := make([]listRow, 0, len(d.items))
	for _, it := range d.items {
		branch := it.Branch
		if branch == "" {
			branch = "(detached)"
		}
		title := branch
		if h := shortHead(it.Head); h != "" {
			title += "  " + d.sty.paint(tokWeak, h)
		}
		rows = append(rows, listRow{ID: it.Directory, Title: title, Hint: it.Directory,
			Mark:   d.current != "" && sameDir(it.Directory, d.current),
			Fields: []string{it.Branch, it.Head, it.Directory}})
	}
	d.list.setRows(rows)
}

func sameDir(a, b string) bool {
	return strings.TrimRight(a, "/") == strings.TrimRight(b, "/")
}

// Directories returns the folders of the visible rows in display order.
func (d *WorkspacesDialog) Directories() []string {
	var out []string
	for _, r := range d.list.visibleRows() {
		out = append(out, r.ID)
	}
	return out
}

// Update implements Updater.
func (d *WorkspacesDialog) Update(msg any) Result {
	switch v := msg.(type) {
	case WorktreesLoaded:
		d.loading, d.err = false, v.Err
		if v.Err == "" {
			d.items = v.Items
			d.rebuild()
		}
	case WorktreeCreated:
		if v.Err == "" {
			d.loading = true
			d.effect(EffWorktreesLoad, "project_id", d.project)
		}
	case WorktreeRemoved:
		if v.Directory != d.target {
			return Result{}
		}
		switch {
		case v.Err != "":
			// The list stays as it was; the app shows the error toast.
			d.step, d.target = removeNone, ""
		case v.Dirty:
			d.step, d.changes = removeForce, v.Changes
		default:
			kept := d.items[:0:0]
			for _, it := range d.items {
				if it.Directory != v.Directory {
					kept = append(kept, it)
				}
			}
			d.items = kept
			d.step, d.target = removeNone, ""
			d.rebuild()
		}
	}
	return Result{}
}

// Key implements Dialog.
func (d *WorkspacesDialog) Key(k Key) Result {
	switch d.step {
	case removeConfirm, removeForce:
		return d.confirmKey(k)
	case removeRunning:
		return Result{} // wait for the Core
	}
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok {
			return Result{Done: true, Accepted: true, Value: WorkspacePicked{SessionID: d.session, Directory: r.ID}}
		}
	case k.Is(KeyWorktreeRemove):
		if r, ok := d.list.cur(); ok {
			d.step, d.target = removeConfirm, r.ID
		}
	case k.Is(KeyWorktreeAdd):
		d.emit(store.DialogOpened{Dialog: store.DialogState{Kind: KindWorktreeName,
			Args: map[string]string{"session_id": d.session, "project_id": d.project}}})
	case k.Is("ctrl+r"):
		d.loading, d.err = true, ""
		d.effect(EffWorktreesLoad, "project_id", d.project)
	default:
		d.list.key(k)
	}
	return Result{}
}

func (d *WorkspacesDialog) confirmKey(k Key) Result {
	switch {
	case k.Text == "y", k.Text == "Y":
		force := ""
		if d.step == removeForce {
			force = "1"
		}
		d.step = removeRunning
		d.effect(EffWorktreeRemove, "directory", d.target, "project_id", d.project, "force", force)
	case k.Cancel(), k.Text == "n", k.Text == "N":
		d.step, d.target = removeNone, ""
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *WorkspacesDialog) Mouse(m Mouse) Result {
	if d.step != removeNone {
		return Result{}
	}
	if r, ok := d.list.mouse(m); ok {
		return Result{Done: true, Accepted: true, Value: WorkspacePicked{SessionID: d.session, Directory: r.ID}}
	}
	return Result{}
}

// Render implements Dialog.
func (d *WorkspacesDialog) Render(w, h int) []string {
	switch d.step {
	case removeConfirm:
		return frame("Remove worktree", []string{fit("Remove the worktree "+d.target+"?", w)}, "y remove  n cancel", w, h)
	case removeRunning:
		return frame("Remove worktree", []string{fit(d.sty.paint(tokWeak, "Removing "+d.target+"..."), w)}, "", w, h)
	case removeForce:
		body := []string{fit(d.sty.paint(tokWarning, "The worktree has uncommitted changes:"), w)}
		for _, l := range strings.Split(strings.TrimSpace(d.changes), "\n") {
			body = append(body, fit("  "+l, w))
		}
		body = append(body, fit("Remove "+d.target+" anyway? The changes are lost.", w))
		return frame("Remove worktree", body, "y remove anyway  n cancel", w, h)
	}
	body := d.list.lines(w, h-2)
	switch {
	case d.loading:
		body = append(body[:1], append([]string{fit(d.sty.paint(tokWeak, "  Loading..."), w)}, body[1:]...)...)
	case d.err != "":
		body = append(body[:1], append([]string{fit(d.sty.errLine(d.err+" (ctrl+r retry)"), w)}, body[1:]...)...)
	}
	return frame("Workspaces", body, "enter switch  ctrl+a new  ctrl+d remove  esc close", w, h)
}

func init() {
	Register(KindWorkspaces, func(env Env, d store.DialogState) *Entry {
		id := d.Args["session_id"]
		if id == "" {
			id = env.State.Route.SessionID
		}
		return &Entry{Dialog: NewWorkspaces(env.State, id), Done: func(_ Env, r Result) Followup {
			p, ok := r.Value.(WorkspacePicked)
			if !ok || !r.Accepted || p.SessionID == "" {
				return Followup{}
			}
			return Followup{Effects: []store.Effect{store.NewEffect(EffSessionDirectory,
				"session_id", p.SessionID, "directory", p.Directory)}}
		}}
	})
}
