package timeline

import "github.com/dhana0123/bellu-code/internal/tui/store"

// ExpandFlags are the expand bits that change how a row renders. They are part
// of the render cache key.
type ExpandFlags uint8

// Flag bits.
const (
	FlagExpanded   ExpandFlags = 1 << iota // this row's body is expanded
	FlagTimestamps                         // timestamps are shown
)

// DefaultExpand is the initial expand state: everything collapsed, timestamps
// hidden.
func DefaultExpand() store.ExpandState { return store.ExpandState{} }

// kindFlag reports whether kind follows a global expand flag, and its value.
func kindFlag(k RowKind, st store.ExpandState) (global, ok bool) {
	switch k {
	case RowReasoning:
		return st.Reasoning, true
	case RowTool, RowToolGroup:
		return st.Tools, true
	}
	return false, false
}

// IsExpanded reports whether row is expanded. A per-row entry wins over the
// global flag of its kind.
func IsExpanded(st store.ExpandState, row Row) bool {
	if v, ok := st.Rows[row.ID]; ok {
		return v
	}
	g, _ := kindFlag(row.Kind, st)
	return g
}

// FlagsFor computes the cache-key flags of row.
func FlagsFor(st store.ExpandState, row Row) ExpandFlags {
	var f ExpandFlags
	if IsExpanded(st, row) {
		f |= FlagExpanded
	}
	if st.Timestamps {
		f |= FlagTimestamps
	}
	return f
}

// ToggleRow flips one row. It returns a new state; the input is not modified.
func ToggleRow(st store.ExpandState, row Row) store.ExpandState {
	next := cloneExpand(st)
	next.Rows[row.ID] = !IsExpanded(st, row)
	return next
}

func toggleKinds(st store.ExpandState, rows []Row, match func(RowKind) bool, set func(*store.ExpandState, bool)) store.ExpandState {
	anyCollapsed, n := false, 0
	for _, r := range rows {
		if match(r.Kind) {
			n++
			if !IsExpanded(st, r) {
				anyCollapsed = true
			}
		}
	}
	// With no matching rows the global flag flips so later rows follow it.
	expand := anyCollapsed
	if n == 0 {
		expand = !globalOf(st, match)
	}
	next := cloneExpand(st)
	set(&next, expand)
	for _, r := range rows {
		if match(r.Kind) {
			delete(next.Rows, r.ID)
		}
	}
	return next
}

func globalOf(st store.ExpandState, match func(RowKind) bool) bool {
	if match(RowReasoning) {
		return st.Reasoning
	}
	return st.Tools
}

// ToggleReasoning expands all reasoning rows if any is collapsed, otherwise
// collapses them all.
func ToggleReasoning(st store.ExpandState, rows []Row) store.ExpandState {
	return toggleKinds(st, rows, func(k RowKind) bool { return k == RowReasoning },
		func(s *store.ExpandState, v bool) { s.Reasoning = v })
}

// ToggleTools expands all tool rows if any is collapsed, otherwise collapses
// them all.
func ToggleTools(st store.ExpandState, rows []Row) store.ExpandState {
	return toggleKinds(st, rows, func(k RowKind) bool { return k == RowTool || k == RowToolGroup },
		func(s *store.ExpandState, v bool) { s.Tools = v })
}

// ToggleTimestamps shows timestamps when hidden and hides them when shown.
func ToggleTimestamps(st store.ExpandState) store.ExpandState {
	next := cloneExpand(st)
	next.Timestamps = !st.Timestamps
	return next
}

func cloneExpand(st store.ExpandState) store.ExpandState {
	next := st
	next.Rows = make(map[string]bool, len(st.Rows)+1)
	for k, v := range st.Rows {
		next.Rows[k] = v
	}
	return next
}

// ToggleThinking advances the Thinking_Mode (shown, collapsed, hidden) and
// sets the reasoning expand flag to match: shown expands every reasoning row,
// collapsed and hidden collapse them. Per-row overrides of reasoning rows are
// dropped.
func ToggleThinking(st store.ExpandState, rows []Row) store.ExpandState {
	next := cloneExpand(st)
	next.Thinking = st.Thinking.Next()
	next.Reasoning = next.Thinking == store.ThinkShown
	for _, r := range rows {
		if r.Kind == RowReasoning {
			delete(next.Rows, r.ID)
		}
	}
	return next
}
