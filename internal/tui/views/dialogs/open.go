package dialogs

import (
	"sort"
	"strconv"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// KindOpen is the dialog kind of the Open dialog (Requirement 21.13).
const KindOpen store.DialogKind = "open"

// EffOpenLoad asks the app to load the sessions and the projects (no
// arguments). The result is OpenLoaded.
const EffOpenLoad store.EffectKind = "dlg21_open_load"

// OpenGroupLimit is the number of sessions and of projects the dialog lists.
const OpenGroupLimit = 8

// Headings of the two groups of the Open dialog.
const (
	OpenSessionsHeading = "Recent sessions"
	OpenProjectsHeading = "Recent projects"
)

// OpenProject is one project of the Open dialog. Updated is the time the Core
// last used the project, in unix milliseconds.
type OpenProject struct {
	ID      string
	Name    string
	Root    string
	Updated int64
	Missing bool
}

// OpenLoaded is the result of EffOpenLoad. A failed request carries its error
// and leaves its list nil; the other group still shows.
type OpenLoaded struct {
	Msg
	Sessions    []wire.SessionInfo
	Projects    []OpenProject
	SessionsErr string
	ProjectsErr string
}

// OpenPicked is what the dialog asks the app to do when a row is chosen. For a
// session, Session is the record the Core returned (zero when only the id is
// known). For a project, ProjectID names it.
type OpenPicked struct {
	SessionID string
	Session   wire.SessionInfo
	ProjectID string
}

// OpenDialog lists the 8 newest sessions and the 8 newest projects and filters
// both as the user types (Requirements 21.13 to 21.15).
type OpenDialog struct {
	emitter
	list     pickList
	sty      style
	now      time.Time
	pending  map[string]int
	sessions []wire.SessionInfo
	projects []OpenProject
	sessErr  string
	projErr  string
	loading  bool
}

// NewOpenDialog builds the dialog from the state and asks the app to load the
// lists from the Core.
func NewOpenDialog(st store.State, now time.Time) *OpenDialog {
	d := &OpenDialog{sty: styleOf(st), now: now, pending: st.Pending, loading: true}
	d.list.Empty = "Nothing to open"
	for _, s := range st.SessionList {
		d.sessions = append(d.sessions, wire.SessionInfo{ID: s.ID, Title: s.Title, TimeUpdated: s.TimeUpdated, Busy: s.Busy})
	}
	for _, p := range st.Projects {
		d.projects = append(d.projects, OpenProject{ID: p.ID, Name: p.Name, Root: p.Path})
	}
	d.rebuild()
	d.effect(EffOpenLoad)
	return d
}

// RecentSessions returns the n sessions with the newest TimeUpdated, newest
// first. Equal times keep their given order.
func RecentSessions(list []wire.SessionInfo, n int) []wire.SessionInfo {
	out := append([]wire.SessionInfo(nil), list...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].TimeUpdated > out[j].TimeUpdated })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// RecentProjects returns the n projects with the newest Updated, newest first.
func RecentProjects(list []OpenProject, n int) []OpenProject {
	out := append([]OpenProject(nil), list...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func (d *OpenDialog) rebuild() {
	var rows []listRow
	for _, s := range RecentSessions(d.sessions, OpenGroupLimit) {
		title := s.Title
		if title == "" {
			title = "(untitled)"
		}
		var hint string
		if s.Busy {
			hint = "busy"
		}
		if n := d.pending[s.ID]; n > 0 {
			if hint != "" {
				hint += " "
			}
			hint += d.sty.paint("warning", "["+strconv.Itoa(n)+" pending]") // Requirement 21.16
		}
		if age := sessionAge(d.now, s.TimeUpdated); age != "" {
			if hint != "" {
				hint += " "
			}
			hint += age
		}
		rows = append(rows, listRow{ID: "s:" + s.ID, Title: title, Hint: hint, Group: OpenSessionsHeading,
			Fields: []string{title}})
	}
	for _, p := range RecentProjects(d.projects, OpenGroupLimit) {
		name := p.Name
		if name == "" {
			name = p.Root
		}
		hint := p.Root
		if p.Missing {
			hint = "missing"
		}
		rows = append(rows, listRow{ID: "p:" + p.ID, Title: name, Hint: hint, Group: OpenProjectsHeading,
			Fields: []string{name, p.Root}, Disabled: p.Missing})
	}
	d.list.setRows(rows)
}

// IDs returns the ids of the visible rows in display order.
func (d *OpenDialog) IDs() []string {
	var out []string
	for _, r := range d.list.visibleRows() {
		out = append(out, r.ID)
	}
	return out
}

// Update implements Updater.
func (d *OpenDialog) Update(msg any) Result {
	v, ok := msg.(OpenLoaded)
	if !ok {
		return Result{}
	}
	d.loading = false
	// A group that failed keeps what it showed (Requirement 21.15).
	d.sessErr, d.projErr = v.SessionsErr, v.ProjectsErr
	if v.SessionsErr == "" {
		d.sessions = v.Sessions
	}
	if v.ProjectsErr == "" {
		d.projects = v.Projects
	}
	d.rebuild()
	return Result{}
}

func (d *OpenDialog) pick(r listRow) Result {
	if r.Disabled {
		return Result{}
	}
	id := r.ID[2:]
	if r.ID[0] == 's' {
		p := OpenPicked{SessionID: id}
		for _, s := range d.sessions {
			if s.ID == id && s.ProjectID != "" {
				p.Session = s
			}
		}
		return Result{Done: true, Accepted: true, Value: p}
	}
	return Result{Done: true, Accepted: true, Value: OpenPicked{ProjectID: id}}
}

// Key implements Dialog.
func (d *OpenDialog) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok {
			return d.pick(r)
		}
	case k.Is("ctrl+r"):
		d.loading, d.sessErr, d.projErr = true, "", ""
		d.effect(EffOpenLoad)
	default:
		d.list.key(k)
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *OpenDialog) Mouse(m Mouse) Result {
	if r, ok := d.list.mouse(m); ok {
		return d.pick(r)
	}
	return Result{}
}

// Render implements Dialog.
func (d *OpenDialog) Render(w, h int) []string {
	var head []string
	if d.sessErr != "" {
		head = append(head, fit(d.sty.errLine("Could not load sessions: "+d.sessErr+" (ctrl+r retry)"), w))
	}
	if d.projErr != "" {
		head = append(head, fit(d.sty.errLine("Could not load projects: "+d.projErr+" (ctrl+r retry)"), w))
	}
	if d.loading {
		head = append(head, fit(d.sty.paint(tokWeak, "  Loading..."), w))
	}
	body := d.list.lines(w, h-2-len(head))
	if len(body) > 0 {
		body = append(body[:1], append(head, body[1:]...)...)
	}
	return frame("Open", body, "enter open  ctrl+r reload  esc cancel", w, h)
}

func init() {
	Register(KindOpen, func(env Env, _ store.DialogState) *Entry {
		return &Entry{Dialog: NewOpenDialog(env.State, env.Now), Done: func(_ Env, r Result) Followup {
			if p, ok := r.Value.(OpenPicked); ok && r.Accepted {
				return Followup{Msgs: []any{p}}
			}
			return Followup{}
		}}
	})
}
