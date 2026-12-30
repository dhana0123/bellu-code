package dialogs

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// sessionEntry is one session of the list.
type sessionEntry struct {
	ID        string
	Title     string
	ProjectID string
	Project   string
	Updated   int64
	Busy      bool
}

// SessionList lists the sessions with title, project, age and busy state,
// grouped by project like the Web_App navigation: projects ordered by their
// most recent session, sessions newest first (Requirement 9.1). Typing filters
// by title or project, ignoring case (9.2). It also renames and deletes the
// session under the cursor through the rename and confirm dialogs.
type SessionList struct {
	emitter
	list     pickList
	entries  []sessionEntry
	projects []store.Project
	open     string
	now      time.Time
	sty      style
}

// NewSessionList creates the list from the sessions the state holds and asks the
// app to reload them with their projects.
func NewSessionList(st store.State, now time.Time) *SessionList {
	d := &SessionList{projects: st.Projects, open: st.Route.SessionID, now: now, sty: styleOf(st)}
	d.list.Empty = "No sessions match"
	for _, s := range st.SessionList {
		e := sessionEntry{ID: s.ID, Title: s.Title, Updated: s.TimeUpdated, Busy: s.Busy}
		if ss := st.Sessions[s.ID]; ss != nil {
			e.ProjectID = ss.Meta.ProjectID
			e.Project = d.projectName(ss.Meta.ProjectID, ss.Meta.Directory)
		} else {
			e.Project = d.projectName("", "")
		}
		d.entries = append(d.entries, e)
	}
	d.rebuild()
	d.effect(EffLoadSessionList)
	return d
}

func (d *SessionList) projectName(id, dir string) string {
	for _, p := range d.projects {
		if p.ID == id && p.Name != "" {
			return p.Name
		}
	}
	if dir != "" {
		return filepath.Base(dir)
	}
	if id != "" {
		return id
	}
	return "Sessions"
}

func (d *SessionList) rebuild() {
	newest := map[string]int64{}
	for _, e := range d.entries {
		if e.Updated > newest[e.Project] {
			newest[e.Project] = e.Updated
		}
	}
	sorted := append([]sessionEntry(nil), d.entries...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Project != b.Project {
			if newest[a.Project] != newest[b.Project] {
				return newest[a.Project] > newest[b.Project]
			}
			return a.Project < b.Project
		}
		return a.Updated > b.Updated
	})
	// Pinned sessions come first, in the order they were pinned, under their own
	// heading (Requirement 21.60).
	pinned := Pins().List()
	byID := make(map[string]sessionEntry, len(sorted))
	for _, e := range sorted {
		byID[e.ID] = e
	}
	var pinRows []sessionEntry
	isPinned := map[string]bool{}
	for _, id := range pinned {
		if e, ok := byID[id]; ok && !isPinned[id] {
			isPinned[id] = true
			pinRows = append(pinRows, e)
		}
	}
	if len(pinRows) > 0 {
		rest := sorted[:0:0]
		for _, e := range sorted {
			if !isPinned[e.ID] {
				rest = append(rest, e)
			}
		}
		sorted = append(pinRows, rest...)
	}
	rows := make([]listRow, 0, len(sorted))
	for _, e := range sorted {
		title := e.Title
		if strings.TrimSpace(title) == "" {
			title = "(untitled)"
		}
		hint := sessionAge(d.now, e.Updated)
		if e.Busy {
			hint = "busy " + hint
		}
		row := listRow{ID: e.ID, Title: title, Hint: hint, Group: e.Project, Mark: e.ID == d.open,
			Fields: []string{title, e.Project}}
		if isPinned[e.ID] {
			row.Group = PinnedHeading
			row.GroupPaint = func(s string) string { return d.sty.paint(tokPrimary, s) }
			row.Title = PinMark + " " + title
		}
		rows = append(rows, row)
	}
	d.list.setRows(rows)
}

// IDs returns the ids of the visible rows in display order.
func (d *SessionList) IDs() []string {
	var out []string
	for _, r := range d.list.visibleRows() {
		out = append(out, r.ID)
	}
	return out
}

// Filter returns the search text.
func (d *SessionList) Filter() string { return d.list.filter }

// sessionAge formats the time since ms (unix milliseconds) as "now", "5m",
// "3h", "2d" or "6w".
func sessionAge(now time.Time, ms int64) string {
	if ms <= 0 {
		return ""
	}
	dur := now.Sub(time.UnixMilli(ms))
	switch {
	case dur < time.Minute:
		return "now"
	case dur < time.Hour:
		return fmt.Sprintf("%dm", int(dur/time.Minute))
	case dur < 24*time.Hour:
		return fmt.Sprintf("%dh", int(dur/time.Hour))
	case dur < 14*24*time.Hour:
		return fmt.Sprintf("%dd", int(dur/(24*time.Hour)))
	}
	return fmt.Sprintf("%dw", int(dur/(7*24*time.Hour)))
}

func (d *SessionList) title(id string) string {
	for _, e := range d.entries {
		if e.ID == id {
			return e.Title
		}
	}
	return ""
}

// Key implements Dialog.
func (d *SessionList) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok {
			return Result{Done: true, Accepted: true, Value: SessionPick{ID: r.ID}}
		}
	case k.Is(KeyPinSession):
		if r, ok := d.list.cur(); ok {
			Pins().Toggle(r.ID)
			d.rebuild()
			d.list.moveTo(r.ID)
		}
	case k.Is("ctrl+r"):
		if r, ok := d.list.cur(); ok {
			d.emit(store.DialogOpened{Dialog: store.DialogState{Kind: KindRename,
				Args: map[string]string{"session_id": r.ID, "title": d.title(r.ID)}}})
		}
	case k.Is("ctrl+d"):
		if r, ok := d.list.cur(); ok {
			d.emit(store.DialogOpened{Dialog: store.DialogState{Kind: KindConfirm,
				Args: map[string]string{"op": ConfirmDeleteSession, "session_id": r.ID, "title": d.title(r.ID)}}})
		}
	default:
		d.list.key(k)
	}
	return Result{}
}

// Update implements Updater.
func (d *SessionList) Update(msg any) Result {
	switch v := msg.(type) {
	case SessionsListed:
		// The list from the Core is complete: a pin for a session it does not
		// hold is dropped (Requirement 21.61).
		have := make(map[string]bool, len(v.Sessions))
		for _, in := range v.Sessions {
			have[in.ID] = true
		}
		Pins().Prune(func(id string) bool { return have[id] })
		d.entries = d.entries[:0]
		for _, in := range v.Sessions {
			d.entries = append(d.entries, sessionEntry{ID: in.ID, Title: in.Title, ProjectID: in.ProjectID,
				Project: d.projectName(in.ProjectID, in.Directory), Updated: in.TimeUpdated, Busy: in.Busy})
		}
		d.rebuild()
	case SessionOp:
		if v.Err != "" {
			return Result{}
		}
		switch v.Op {
		case "rename":
			for i := range d.entries {
				if d.entries[i].ID == v.SessionID {
					d.entries[i].Title = v.Title
				}
			}
		case "delete":
			kept := d.entries[:0]
			for _, e := range d.entries {
				if e.ID != v.SessionID {
					kept = append(kept, e)
				}
			}
			d.entries = kept
		}
		d.rebuild()
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *SessionList) Mouse(m Mouse) Result {
	if r, ok := d.list.mouse(m); ok {
		return Result{Done: true, Accepted: true, Value: SessionPick{ID: r.ID}}
	}
	return Result{}
}

// Render implements Dialog.
func (d *SessionList) Render(w, h int) []string {
	return frame("Sessions", d.list.lines(w, h-2), "enter open  ctrl+o pin  ctrl+r rename  ctrl+d delete  esc cancel", w, h)
}

// NewDeleteConfirm asks to delete the session with the given title. The title
// is named in the message (Requirement 9.7).
func NewDeleteConfirm(title string) *Confirm {
	if strings.TrimSpace(title) == "" {
		title = "(untitled)"
	}
	return NewConfirm("Delete session", "Delete the session \""+title+"\"?\nThis cannot be undone.")
}
