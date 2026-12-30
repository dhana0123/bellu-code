package timeline

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// MessagePart is the part id in the Anchor of a row for a whole message
// (Requirement 21.80).
const MessagePart = "message"

// AnchorID is the Anchor identifier `<message id>/<part id>`. An empty part id
// names the whole message.
func AnchorID(messageID, partID string) string {
	if partID == "" {
		partID = MessagePart
	}
	return messageID + "/" + partID
}

// SplitAnchor splits an Anchor identifier at its first slash. ok is false for
// an identifier without a message id or a part id.
func SplitAnchor(a string) (messageID, partID string, ok bool) {
	i := strings.IndexByte(a, '/')
	if i <= 0 || i == len(a)-1 {
		return "", "", false
	}
	return a[:i], a[i+1:], true
}

// RowAnchor is the Anchor of a row. Rows made from a message part carry the
// identifier `<message id>/<part id>` as their row id; a row without an id
// takes the whole-message Anchor.
func RowAnchor(r Row) string {
	if r.ID != "" {
		return r.ID
	}
	return AnchorID(r.MessageID, r.PartID)
}

// partAnchor is the Anchor of one part inside a group or activity row.
func partAnchor(r Row, p wire.Part) string {
	mid := p.MessageID
	if mid == "" {
		mid = r.MessageID
	}
	return AnchorID(mid, p.ID)
}

// Anchors lists the Anchor of every row and of every part folded into a group
// or activity row, in order, without repeats.
func Anchors(rows []Row) []string {
	seen := map[string]bool{}
	var out []string
	add := func(a string) {
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	for _, r := range rows {
		add(RowAnchor(r))
		for _, c := range r.Children {
			add(RowAnchor(c))
		}
		for _, p := range r.Parts {
			add(partAnchor(r, p))
		}
	}
	return out
}

// FindAnchor returns the index of the top-level row that holds the Anchor: the
// row itself, or the group or activity row that contains the part. The
// whole-message Anchor `<message id>/message` names the first row of the
// message unless a row has that exact identifier. ok is false when no row
// holds it.
func FindAnchor(rows []Row, anchor string) (int, bool) {
	if anchor == "" {
		return 0, false
	}
	for i, r := range rows {
		if RowAnchor(r) == anchor {
			return i, true
		}
	}
	for i, r := range rows {
		for _, c := range r.Children {
			if RowAnchor(c) == anchor {
				return i, true
			}
		}
		for _, p := range r.Parts {
			if partAnchor(r, p) == anchor {
				return i, true
			}
		}
	}
	if mid, part, ok := SplitAnchor(anchor); ok && part == MessagePart {
		for i, r := range rows {
			if r.MessageID == mid {
				return i, true
			}
		}
	}
	return 0, false
}

// ExpandForAnchor returns the expand state that shows the Anchor: a collapsed
// group or activity row that contains it, and a collapsed group inside an
// activity row, are expanded. The input is not modified; when nothing needs
// to open, the state is returned as it is.
func ExpandForAnchor(st store.ExpandState, rows []Row, anchor string) store.ExpandState {
	i, ok := FindAnchor(rows, anchor)
	if !ok {
		return st
	}
	r := rows[i]
	var open []Row
	if r.Kind == RowToolGroup || r.Kind == RowActivity {
		open = append(open, r)
	}
	for _, c := range r.Children {
		if c.Kind != RowToolGroup {
			continue
		}
		for _, p := range c.Parts {
			if partAnchor(c, p) == anchor {
				open = append(open, c)
				break
			}
		}
	}
	next := st
	copied := false
	for _, g := range open {
		if IsExpanded(next, g) {
			continue
		}
		if !copied {
			next = cloneExpand(st)
			copied = true
		}
		next.Rows[g.ID] = true
	}
	return next
}

// GoTo scrolls so that the row holding the Anchor is the first visible row,
// within the scroll limits, and opens the groups that contain it. When the
// Anchor is not in rows, or the layout has no such row, it returns the inputs
// unchanged and ok=false (Requirement 21.81). The layout must hold the heights
// of the rows before the expansion; the caller lays out again after it.
func GoTo(l *Layout, rows []Row, st store.ExpandState, scroll store.ScrollState, anchor string, viewport int) (store.ExpandState, store.ScrollState, bool) {
	i, ok := FindAnchor(rows, anchor)
	if !ok || l == nil {
		return st, scroll, false
	}
	top, ok := l.Top(rows[i].ID)
	if !ok {
		return st, scroll, false
	}
	if viewport < 1 {
		viewport = 1
	}
	return ExpandForAnchor(st, rows, anchor), l.StateAt(top, viewport, scroll), true
}

// LastUserRow returns the index of the last user message row.
func LastUserRow(rows []Row) (int, bool) {
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Kind == RowUser {
			return i, true
		}
	}
	return 0, false
}

// LastErrorAnchor returns the Anchor of the last failing row: an error row, or
// a tool call that failed (including one inside a group).
func LastErrorAnchor(rows []Row) (string, bool) {
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		for j := len(r.Children) - 1; j >= 0; j-- {
			if a, ok := LastErrorAnchor([]Row{r.Children[j]}); ok {
				return a, true
			}
		}
		if len(r.Children) > 0 {
			continue
		}
		if r.Kind == RowError {
			return RowAnchor(r), true
		}
		for j := len(r.Parts) - 1; j >= 0; j-- {
			if t, ok := r.Parts[j].Tool(); ok && t.Status == "error" {
				return partAnchor(r, r.Parts[j]), true
			}
		}
	}
	return "", false
}

// RequestAnchor returns the Anchor of the row of the tool call callID, the
// call a permission or question request belongs to.
func RequestAnchor(rows []Row, callID string) (string, bool) {
	if callID == "" {
		return "", false
	}
	for _, r := range rows {
		for _, p := range r.Parts {
			if p.CallID == callID {
				return partAnchor(r, p), true
			}
		}
	}
	return "", false
}
