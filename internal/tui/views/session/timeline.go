package session

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
)

// Row ids of rows the view adds to the Timeline. They never collide with a
// message row id, which is "<message>/<part>".
const (
	rowLoading  = "x/loading"
	rowCompact  = "x/compact"
	rowCompDone = "x/compact-result"
	rowErrPref  = store.ErrorRowAnchorPrefix
)

// LoadingText is the text of the loading indicator.
const LoadingText = "⠋ Loading session…"

// renderTimeline returns exactly h lines for the Timeline of a session.
func (v *View) renderTimeline(env app.Env, id string, ss *store.SessionState, w, h int) []string {
	s := v.sess(id)
	s.viewport = h
	s.viewW = w
	rows, ids, _ := v.syncRows(env, id, ss, s)
	if s.jumpTo != "" {
		v.scrollToMessage(s, s.jumpTo)
	}
	if s.jumpAnchor != "" || s.jumpAction != "" {
		v.applyPendingAnchor(env, id, ss, s)
	}
	if ss != nil {
		s.expand.Timestamps = s.expand.Timestamps || env.State.Prefs.Timestamps
	}
	themeID := renderKey(env)
	fn := v.rowRenderer(env, v.rowTimes(ss))
	var lines []string
	for pass := 0; pass < 2; pass++ { // the second pass uses the measured heights
		lines = s.layout.Window(s.cache, fn, rows, s.expand, themeID, w, s.scroll, h)
		v.measure(s, ids)
	}
	total := s.layout.Total()
	if total > s.lastTotal && !s.scroll.Pinned {
		s.scroll = timeline.NoteNewContent(s.scroll)
	}
	if s.scroll.Pinned {
		s.scroll.NewBelow = false
	}
	s.lastTotal = total
	if len(lines) > h {
		lines = lines[len(lines)-h:]
	}
	v.highlightLines(env, id, s, lines, s.layout.Offset(s.scroll, h))
	// Short content sits at the top; the rest of the area is blank.
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines
}

// syncRows builds the rows of the session and rebuilds the layout when their
// ids changed. It reports whether it did.
func (v *View) syncRows(env app.Env, id string, ss *store.SessionState, s *sessState) (rows []timeline.Row, ids []string, rebuilt bool) {
	rows = v.buildRows(env, id, ss, s)
	s.rows = rows
	ids = make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	sig := strings.Join(ids, "\x00")
	if s.layout == nil || s.sig != sig {
		hs := make([]int, len(ids))
		for i, rid := range ids {
			hs[i] = max(s.heights[rid], 1)
		}
		s.layout = timeline.NewLayout(ids, hs)
		s.sig = sig
		rebuilt = true
	}
	return rows, ids, rebuilt
}

// prepareLayout computes the layout of the next frame before the body
// decorators choose their columns: it builds the rows and, when the layout was
// rebuilt, renders them at width w to learn their heights. The Scrollbar reads
// the total of this layout, the one the frame draws.
func (v *View) prepareLayout(env app.Env, id string, w, h int) {
	s := v.sess(id)
	ss := env.State.Sessions[id]
	rows, ids, rebuilt := v.syncRows(env, id, ss, s)
	if !rebuilt || len(rows) == 0 {
		return
	}
	expand := s.expand
	if ss != nil {
		expand.Timestamps = expand.Timestamps || env.State.Prefs.Timestamps
	}
	fn := v.rowRenderer(env, v.rowTimes(ss))
	for pass := 0; pass < 2; pass++ {
		s.layout.Window(s.cache, fn, rows, expand, renderKey(env), w, s.scroll, h)
		v.measure(s, ids)
	}
}

// measure stores the row heights the layout learned, so a rebuilt layout starts
// from real heights.
func (v *View) measure(s *sessState, ids []string) {
	for i, rid := range ids {
		top, ok := s.layout.Top(rid)
		if !ok {
			continue
		}
		next := s.layout.Total()
		if i+1 < len(ids) {
			if t, ok := s.layout.Top(ids[i+1]); ok {
				next = t
			}
		}
		if hgt := next - top; hgt > 0 {
			s.heights[rid] = hgt
		}
	}
}

// buildRows builds the message rows plus the rows the view adds: loading,
// compaction progress and result, and session errors.
func (v *View) buildRows(env app.Env, id string, ss *store.SessionState, s *sessState) []timeline.Row {
	loading := ss == nil || ss.Loading == store.LoadLoading || ss.Loading == store.LoadNone
	var msgs []*store.MessageState
	if ss != nil {
		msgs = ss.OrderedMessages()
	}
	open := map[string]bool{}
	for _, p := range env.State.Prompts.Questions {
		if p.SessionID == id && p.CallID != "" {
			open[p.CallID] = true
		}
	}
	var rows []timeline.Row
	switch {
	case len(msgs) == 0 && loading:
		// An empty session is not announced while its messages are loading.
	default:
		rows = timeline.BuildRows(msgs, timeline.RowOpts{
			Grouping: timeline.GroupAuto, OpenCallIDs: open, Thinking: s.expand.Thinking,
			SessionID: id, State: &env.State,
		})
	}
	if ss != nil && ss.Loading == store.LoadFailed {
		rows = append(rows, timeline.Row{Kind: timeline.RowError, ID: rowErrPref + "load", Text: "Could not load this session. Retrying…"})
	}
	if loading && s.slowLoad {
		rows = append(rows, timeline.Row{Kind: timeline.RowStatus, ID: rowLoading, Text: LoadingText})
	}
	if ss != nil {
		for i, e := range ss.Errors {
			rows = append(rows, timeline.Row{Kind: timeline.RowError, ID: rowErrPref + itoa(i), Text: e.Text})
		}
	}
	rows = append(rows, s.extra...)
	return timeline.MarkGaps(rows)
}

// rowRenderer renders one row. Tool rows go through the tool renderers,
// assistant text through Markdown. A panic in one renderer shows an error row
// for that row only.
func (v *View) rowRenderer(env app.Env, times map[string]int64) timeline.RenderFunc {
	prof := v.profile(env)
	limit := env.State.Prefs.ToolOutputLines
	wrap := env.State.Prefs.Bool("diff_wrap")
	source := markdownSource(env)
	return func(row timeline.Row, width int, _ string, flags timeline.ExpandFlags) (lines []string) {
		if width < 1 {
			width = 1
		}
		defer func() {
			if r := recover(); r != nil {
				lines = tools.ErrorRow(prof, width, "row "+row.ID+" failed to render")
			}
		}()
		// Rows that a post-row pass added have their own renderer, and the
		// registered line decorators see every row (task 23.1 hooks).
		rctx := timeline.RowRenderCtx{Width: width, Profile: prof, Flags: flags, Expanded: flags&timeline.FlagExpanded != 0}
		gap := func(l []string) []string {
			if row.Gap && len(l) > 0 {
				return append([]string{""}, l...)
			}
			return l
		}
		if out, ok := timeline.RenderRegistered(row, rctx); ok {
			return gap(timeline.DecorateLines(row, rctx, out))
		}
		return gap(timeline.DecorateLines(row, rctx, v.baseRow(env, times, prof, limit, wrap, source, row, width, flags)))
	}
}

// baseRow draws the rows that BuildRows makes.
func (v *View) baseRow(env app.Env, times map[string]int64, prof theme.Profile, limit int, wrap, source bool, row timeline.Row, width int, flags timeline.ExpandFlags) (lines []string) {
	expanded := flags&timeline.FlagExpanded != 0
	stamp := ""
	if flags&timeline.FlagTimestamps != 0 {
		if t := times[row.MessageID]; t > 0 {
			stamp = time.UnixMilli(t).Format("15:04") + " "
		}
	}
	switch row.Kind {
	case timeline.RowUser:
		// The user message is a gray block the full width, with the primary
		// bar on its left, a padding line above and below the text, and a
		// blank line under it, so the reply reads apart from the question.
		bg := render.TokenBGSGR(prof, "surface-raised-base-hover")
		bar := render.TokenSGR(prof, "primary") + "▌"
		strong := render.TokenSGR(prof, "text-strong")
		if prof.NoColor || prof.Theme == nil || bg == "" {
			bg, bar, strong = "", "▌", ""
		}
		tw := max(width-3, 1) // bar, space, text, one cell on the right
		block := func(text, fg string) string {
			text = render.Truncate(text, tw)
			pad := strings.Repeat(" ", max(width-2-render.Width(text), 0))
			if bg == "" {
				return bar + " " + text
			}
			return bg + bar + " " + fg + text + pad + render.Reset
		}
		wrapped := render.Wrap(row.Text, tw)
		hidden := 0
		if !expanded && len(wrapped) > userMaxLines {
			hidden = len(wrapped) - userShownLines
			wrapped = wrapped[:userShownLines]
		}
		out := []string{}
		if bg != "" {
			out = append(out, block("", ""))
		}
		for i, l := range wrapped {
			if i == 0 && stamp != "" {
				l = stamp + l
			}
			out = append(out, block(l, strong))
		}
		if hidden > 0 {
			out = append(out, block("… "+itoa(hidden)+" more lines · click to show all", render.TokenSGR(prof, "text-weak")))
		}
		if bg != "" {
			out = append(out, block("", ""))
		}
		return append(out, "")
	case timeline.RowAssistantText:
		out := timeline.RenderText(row.Text, width, prof, source, false)
		if stamp != "" {
			out = append([]string{strings.TrimSpace(stamp)}, out...)
		}
		return out
	case timeline.RowReasoning:
		return reasoningLines(row.Text, width, expanded, source, prof)
	case timeline.RowTool, timeline.RowToolGroup:
		return tools.RenderRow(row, tools.RenderCtx{Width: width, Profile: prof, Expanded: expanded, ShellLimit: limit, DiffWrap: wrap})
	case timeline.RowDiff:
		return timeline.RenderDiffWrap(diffText(row), width, wrap, prof)
	case timeline.RowError:
		var out []string
		for _, l := range render.Wrap("✗ "+row.Text, width) {
			out = append(out, prof.Paint(theme.RoleError, l))
		}
		return out
	case timeline.RowStatus:
		text := row.Text
		if text == "" {
			text = row.TypeName
		}
		return clip([]string{"• " + text}, width)
	case timeline.RowEmpty:
		return clip([]string{row.Text}, width)
	}
	return clip([]string{"· " + row.TypeName + " (no renderer)"}, width)
}

// A user message longer than userMaxLines wrapped lines shows its first
// userShownLines until it is expanded.
const (
	userMaxLines   = 10
	userShownLines = 6
)

// userLong reports whether a user message is collapsed at width w.
func userLong(text string, w int) bool {
	return len(render.Wrap(text, max(w-2, 1))) > userMaxLines
}

func clip(lines []string, w int) []string {
	for i, l := range lines {
		lines[i] = render.Truncate(l, w)
	}
	return lines
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return "…"
	}
	return s
}

// diffText reads the patch of a diff row from its part data.
func diffText(row timeline.Row) string {
	if len(row.Parts) == 0 {
		return ""
	}
	var d struct {
		Patch string `json:"patch"`
		Diff  string `json:"diff"`
		Text  string `json:"text"`
	}
	if json.Unmarshal(row.Parts[0].Data, &d) != nil {
		return ""
	}
	for _, s := range []string{d.Patch, d.Diff, d.Text} {
		if s != "" {
			return s
		}
	}
	return ""
}
