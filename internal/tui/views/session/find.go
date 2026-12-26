package session

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// NoMatches is shown in the Find_Bar when the query has no match.
const NoMatches = "no matches"

// findState is the Find_Bar of one session. Matches are looked up over the
// rows of the last frame, so the query follows resize and streaming.
type findState struct {
	Open  bool
	Query string
	Cur   int
}

// Find_Bar keys. The bar owns the keys while it is open: enter (the submit
// action) and down select the next match, shift+enter (the newline action)
// and up select the previous one, and esc closes it. ctrl+n and ctrl+p are not
// used because ctrl+p is the command palette.

// searchRows returns the rows find looks in: a collapsed reasoning row
// contributes only the line it shows.
func (s *sessState) searchRows(rows []timeline.Row) []timeline.Row {
	out := make([]timeline.Row, len(rows))
	copy(out, rows)
	for i, r := range out {
		if r.Kind == timeline.RowReasoning && !timeline.IsExpanded(s.expand, r) {
			out[i].Text = firstLine(r.Text)
		}
	}
	return out
}

func (s *sessState) matches() []timeline.Match {
	if !s.find.Open || s.find.Query == "" {
		return nil
	}
	return timeline.FindMatches(s.searchRows(s.rows), s.find.Query)
}

// findBar draws the Find_Bar line.
func (v *View) findBar(env app.Env, s *sessState, w int) string {
	f := s.find
	line := "Find: " + f.Query + "▏"
	if f.Query != "" {
		if n := len(s.matches()); n == 0 {
			line += "  " + v.profile(env).Paint(theme.RoleError, NoMatches)
		} else {
			line += "  " + itoa(min(f.Cur, n-1)+1) + "/" + itoa(n)
		}
	}
	return render.Truncate(line, w)
}

// themeKey is the theme part of the render cache key.
func themeKey(env app.Env) string {
	return fmt.Sprintf("%s/%s/%p/wrap=%t", env.State.Theme.Name, env.State.Theme.Mode, env.State.Theme.Colors, env.State.Prefs.Bool("diff_wrap"))
}

func (v *View) rowTimes(ss *store.SessionState) map[string]int64 {
	times := map[string]int64{}
	if ss != nil {
		for _, m := range ss.OrderedMessages() {
			times[m.Meta.ID] = m.Meta.TimeCreated
		}
	}
	return times
}

// matchTarget finds where the current match is drawn: the absolute Timeline
// line and its occurrence index within that line. When the rendered row hides
// the match (Markdown markers, a match split by wrapping) it falls back to the
// top of the row with occurrence -1.
func (v *View) matchTarget(env app.Env, id string, s *sessState, ms []timeline.Match) (line, occ int, ok bool) {
	if len(ms) == 0 || s.layout == nil || s.viewW < 1 {
		return 0, 0, false
	}
	m := ms[min(s.find.Cur, len(ms)-1)]
	if m.Row >= len(s.rows) {
		return 0, 0, false
	}
	k := 0
	for _, o := range ms {
		if o.Row == m.Row && (o.Line < m.Line || o.Line == m.Line && o.Start < m.Start) {
			k++
		}
	}
	row := s.rows[m.Row]
	top, found := s.layout.Top(row.ID)
	if !found {
		return 0, 0, false
	}
	fn := v.rowRenderer(env, v.rowTimes(env.State.Sessions[id]))
	lines := s.cache.Render(fn, row, s.viewW, themeKey(env), timeline.FlagsFor(s.expand, row))
	for i, l := range lines {
		n := len(timeline.FindInLine(stripANSI(l), s.find.Query))
		if k < n {
			return top + i, k, true
		}
		k -= n
	}
	return top, -1, true
}

// scrollToMatch brings the current match into view. It leaves the scroll
// position alone when there is no match or the match is already visible.
func (v *View) scrollToMatch(env app.Env, id string, s *sessState) {
	ms := s.matches()
	line, _, ok := v.matchTarget(env, id, s, ms)
	if !ok {
		return
	}
	vp := max(s.viewport, 1)
	off := s.layout.Offset(s.scroll, vp)
	if line >= off && line < off+vp {
		return
	}
	s.scroll = s.layout.StateAt(line-vp/2, vp, s.scroll)
}

// findStep moves the current match by dir (wrapping) and scrolls to it.
func (v *View) findStep(env app.Env, id string, s *sessState, dir int) {
	n := len(s.matches())
	if n == 0 {
		return
	}
	s.find.Cur = timeline.WrapIndex(min(s.find.Cur, n-1), dir, n)
	v.scrollToMatch(env, id, s)
}

// findKey edits the query. Every key is consumed while the bar is open.
func (v *View) findKey(env app.Env, id string, s *sessState, k dialogs.Key) app.Outcome {
	changed := false
	switch {
	case k.Chord.Key == "" && k.Text != "": // paste
		s.find.Query += strings.ReplaceAll(strings.ReplaceAll(k.Text, "\r", ""), "\n", " ")
		changed = true
	case k.Is("backspace"):
		if r := []rune(s.find.Query); len(r) > 0 {
			s.find.Query = string(r[:len(r)-1])
			changed = true
		}
	case k.Text != "" && !k.Chord.Ctrl && !k.Chord.Alt:
		s.find.Query += k.Text
		changed = true
	}
	if changed {
		s.find.Cur = 0
		v.scrollToMatch(env, id, s)
	}
	return app.Outcome{}
}

// findAction handles the shortcut actions while the bar is open.
func (v *View) findAction(env app.Env, id string, s *sessState, a keys.Action) (app.Outcome, bool) {
	switch a {
	case keys.ActSubmit, keys.ActHistoryNext:
		v.findStep(env, id, s, 1)
	case keys.ActNewline, keys.ActHistoryPrev:
		v.findStep(env, id, s, -1)
	case keys.ActInterrupt, keys.ActFind:
		s.find = findState{} // closing keeps the scroll position
	default:
		return app.Outcome{}, false
	}
	return app.Outcome{}, true
}

// ---- highlighting ----

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")

func stripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }

type cell struct {
	pre string // escape sequences before the rune
	r   rune
}

// highlightLine marks every match of query in a rendered line with the
// selection role and the occurrence cur (-1 for none) with the focus role plus
// reverse video, which keeps it distinct from the others with or without color.
func highlightLine(prof theme.Profile, line, query string, cur int) string {
	plain := stripANSI(line)
	spans := timeline.FindInLine(plain, query)
	if len(spans) == 0 {
		return line
	}
	var cells []cell
	pre := ""
	for i := 0; i < len(line); {
		if line[i] == 0x1b {
			if loc := ansiRE.FindStringIndex(line[i:]); loc != nil && loc[0] == 0 {
				pre += line[i : i+loc[1]]
				i += loc[1]
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(line[i:])
		cells = append(cells, cell{pre: pre, r: r})
		pre = ""
		i += n
	}
	var sb strings.Builder
	at := 0
	for n, sp := range spans {
		for ; at < sp[0]; at++ {
			sb.WriteString(cells[at].pre)
			sb.WriteRune(cells[at].r)
		}
		sb.WriteString(cells[sp[0]].pre)
		var m strings.Builder
		for _, c := range cells[sp[0]:sp[1]] {
			m.WriteRune(c.r)
		}
		if n == cur {
			sb.WriteString("\x1b[7m" + prof.Paint(theme.RoleFocus, m.String()))
		} else {
			sb.WriteString(prof.Paint(theme.RoleSelection, m.String()))
		}
		at = sp[1]
	}
	for ; at < len(cells); at++ {
		sb.WriteString(cells[at].pre)
		sb.WriteRune(cells[at].r)
	}
	sb.WriteString(pre)
	return sb.String()
}

// highlightLines marks the matches in the visible lines. off is the Timeline
// line of lines[0].
func (v *View) highlightLines(env app.Env, id string, s *sessState, lines []string, off int) {
	if !s.find.Open || s.find.Query == "" {
		return
	}
	curLine, curOcc, ok := v.matchTarget(env, id, s, s.matches())
	prof := v.profile(env)
	for i, l := range lines {
		occ := -1
		if ok && off+i == curLine {
			occ = curOcc
		}
		lines[i] = highlightLine(prof, l, s.find.Query, occ)
	}
}
