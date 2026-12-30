package dialogs

import (
	"sort"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindSubagents is the dialog kind of the subagent picker.
const KindSubagents store.DialogKind = "subagents"

// SubagentDialog lists the sessions of the Core session tree that contains the
// current session: the root first, then its child sessions depth first with
// siblings in creation order. Enter closes it with a SessionPick.
type SubagentDialog struct {
	list pickList
}

// SubagentRows builds the picker rows from the session list. Depth indents a
// row; the current session is marked.
func SubagentRows(st store.State, current string, now time.Time) []listRow {
	nodes := store.SessionNodes(st)
	byID := map[string]store.SessionNode{}
	title := map[string]string{}
	busy := map[string]bool{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	for _, s := range st.SessionList {
		title[s.ID], busy[s.ID] = s.Title, s.Busy
	}
	if _, ok := byID[current]; !ok {
		return nil
	}
	root := byID[current]
	for i := 0; root.ParentID != "" && i <= len(nodes); i++ {
		p, ok := byID[root.ParentID]
		if !ok {
			break
		}
		root = p
	}
	kids := map[string][]store.SessionNode{}
	for _, n := range nodes {
		if n.ParentID != "" {
			kids[n.ParentID] = append(kids[n.ParentID], n)
		}
	}
	for _, k := range kids {
		sort.SliceStable(k, func(i, j int) bool { return k[i].TimeCreated < k[j].TimeCreated })
	}
	var rows []listRow
	seen := map[string]bool{}
	var walk func(n store.SessionNode, depth int)
	walk = func(n store.SessionNode, depth int) {
		if seen[n.ID] {
			return
		}
		seen[n.ID] = true
		t := strings.TrimSpace(title[n.ID])
		if t == "" {
			t = "(untitled)"
		}
		hint := ""
		if busy[n.ID] {
			hint = "busy"
		}
		rows = append(rows, listRow{ID: n.ID, Title: strings.Repeat("  ", depth) + t, Hint: hint,
			Mark: n.ID == current, Fields: []string{t}})
		for _, c := range kids[n.ID] {
			walk(c, depth+1)
		}
	}
	walk(root, 0)
	_ = now
	return rows
}

// NewSubagentDialog creates the picker for the tree of the current session.
func NewSubagentDialog(st store.State, current string, now time.Time) *SubagentDialog {
	d := &SubagentDialog{}
	d.list.Empty = "No subagent sessions"
	d.list.setRows(SubagentRows(st, current, now))
	d.list.moveTo(current)
	return d
}

// IDs returns the ids of the visible rows in order.
func (d *SubagentDialog) IDs() []string {
	var out []string
	for _, r := range d.list.visibleRows() {
		out = append(out, r.ID)
	}
	return out
}

// Key implements Dialog.
func (d *SubagentDialog) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok {
			return Result{Done: true, Accepted: true, Value: SessionPick{ID: r.ID}}
		}
	default:
		d.list.key(k)
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *SubagentDialog) Mouse(m Mouse) Result {
	if r, ok := d.list.mouse(m); ok {
		return Result{Done: true, Accepted: true, Value: SessionPick{ID: r.ID}}
	}
	return Result{}
}

// Render implements Dialog.
func (d *SubagentDialog) Render(w, h int) []string {
	return frame("Subagent sessions", d.list.lines(w, h-2), "enter open  esc cancel", w, h)
}
