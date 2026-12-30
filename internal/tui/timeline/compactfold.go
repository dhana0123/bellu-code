package timeline

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// CompactionSummary reads the summary of a compaction row from its `compaction`
// part (Requirement 22.9). done is false while the part says it is running or
// failed; the Core writes the part only when the summary exists, so a part
// without a status counts as completed.
func CompactionSummary(r Row) (summary string, done bool) {
	if r.Kind != RowStatus || r.TypeName != "compaction" || len(r.Parts) == 0 {
		return "", false
	}
	var d struct {
		Summary string `json:"summary"`
		Status  string `json:"status"`
	}
	p := r.Parts[0]
	if p.Type != "compaction" || json.Unmarshal(p.Data, &d) != nil {
		return "", false
	}
	return d.Summary, d.Status == "" || d.Status == "completed"
}

// Foldable reports whether a row can fold: a completed compaction with a
// non-empty summary. A running or failed compaction never folds (22.10).
func Foldable(r Row) bool {
	s, done := CompactionSummary(r)
	return done && strings.TrimSpace(s) != ""
}

// FoldState is the set of folded compaction rows of one session, by row ID.
// The zero value folds nothing: summaries are shown until the user folds them.
// A FoldState is a value; the functions below return new ones.
type FoldState map[string]bool

// Folded reports whether the row with id is folded.
func (f FoldState) Folded(id string) bool { return f[id] }

// ToggleFold flips the fold of r. A row that is not Foldable leaves the state
// as it is, so toggling the same row twice restores it (Property 95).
func ToggleFold(f FoldState, r Row) FoldState {
	if !Foldable(r) {
		return f
	}
	next := make(FoldState, len(f)+1)
	for k, v := range f {
		next[k] = v
	}
	if f[r.ID] {
		delete(next, r.ID)
	} else {
		next[r.ID] = true
	}
	return next
}

// UnfoldMatching unfolds every foldable row whose summary contains query (case
// insensitive), so a Find match is never hidden (22.10). An empty query
// returns f.
func UnfoldMatching(f FoldState, rows []Row, query string) FoldState {
	if strings.TrimSpace(query) == "" || len(f) == 0 {
		return f
	}
	var next FoldState
	for _, r := range rows {
		if !f[r.ID] || !Foldable(r) || len(FindInText(r.Text, query)) == 0 {
			continue
		}
		if next == nil {
			next = make(FoldState, len(f))
			for k, v := range f {
				next[k] = v
			}
		}
		delete(next, r.ID)
	}
	if next == nil {
		return f
	}
	return next
}

// LowestFoldable returns the index of the lowest (last) foldable row among the
// rows first..last, the rows in view; when none of them is foldable it is the
// lowest foldable row overall. ok is false when no row is foldable, which
// disables the action `Toggle compaction summary`.
func LowestFoldable(rows []Row, first, last int) (int, bool) {
	for i := min(last, len(rows)-1); i >= max(first, 0); i-- {
		if Foldable(rows[i]) {
			return i, true
		}
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if Foldable(rows[i]) {
			return i, true
		}
	}
	return 0, false
}

var folds = struct {
	mu sync.RWMutex
	m  map[string]FoldState
}{m: map[string]FoldState{}}

// FoldsOf returns the fold state of a session.
func FoldsOf(sessionID string) FoldState {
	folds.mu.RLock()
	defer folds.mu.RUnlock()
	return folds.m[sessionID]
}

// SetFolds replaces the fold state of a session; an empty state frees it.
func SetFolds(sessionID string, f FoldState) {
	folds.mu.Lock()
	defer folds.mu.Unlock()
	if len(f) == 0 {
		delete(folds.m, sessionID)
		return
	}
	folds.m[sessionID] = f
}

// FoldMark is the Ext of a foldable compaction row.
type FoldMark struct{ Folded bool }

func init() {
	// The pass puts the summary into the row text (so Find searches inside it)
	// and keys the row's cache entry to its fold state through Version.
	RegisterPostRows(func(rows []Row, ctx RowCtx) []Row {
		f := FoldsOf(ctx.SessionID)
		var out []Row
		for i, r := range rows {
			if !Foldable(r) {
				continue
			}
			if out == nil {
				out = append([]Row(nil), rows...)
			}
			s, _ := CompactionSummary(r)
			r.Text = s
			r.Ext = FoldMark{Folded: f.Folded(r.ID)}
			r.Version *= 2
			if f.Folded(r.ID) {
				r.Version++
			}
			out[i] = r
		}
		if out == nil {
			return rows
		}
		return out
	})
	RegisterLineDecorator(func(row Row, ctx RowRenderCtx, lines []string) []string {
		m, ok := row.Ext.(FoldMark)
		if !ok || !Foldable(row) {
			return lines
		}
		sign := "−"
		if m.Folded {
			sign = "+"
		}
		out := []string{render.Truncate(sign+" Compaction summary", ctx.Width)}
		if m.Folded {
			return out
		}
		for _, l := range render.Wrap(strings.TrimSpace(row.Text), max(ctx.Width-2, 1)) {
			out = append(out, render.Truncate("  "+mutedText(ctx, l), ctx.Width))
		}
		return out
	})
}

// mutedText paints text in the `text-weak` token.
func mutedText(ctx RowRenderCtx, s string) string {
	return render.Style(render.TokenSGR(ctx.Profile, MutedToken), s)
}
