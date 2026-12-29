package pages

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// The findings page draws like the Web_App findings list: grouped rows with a
// severity bar, a short id, a status glyph, the title, the location, a
// category chip and the age; on a wide terminal the selected finding opens in
// a detail pane on the right.

// findingsPaneMin is the width from which the detail pane is shown.
const findingsPaneMin = 110

// seg is a run of text with an optional color token and bold.
type seg struct {
	text string
	tok  theme.Token
	bold bool
}

// tokRGB is the color of a token in the current theme, ok false without color.
func tokRGB(env app.Env, noColor bool, tok theme.Token) (theme.RGB, bool) {
	th := theme.Or(env.State.Theme.Colors)
	if noColor || th == nil || tok == "" {
		return theme.RGB{}, false
	}
	mode := theme.Dark
	if env.State.Theme.Mode == "light" {
		mode = theme.Light
	}
	c, err := th.ColorAt(mode, tok, theme.Truecolor)
	return c, err == nil
}

// drawSegs renders segments into exactly w cells. A selected row is drawn on
// the brand fill with dark text; the severity bar keeps its color.
func drawSegs(env app.Env, noColor bool, segs []seg, w int, selected bool) string {
	var b strings.Builder
	used := 0
	fill := ""
	if selected {
		if noColor || theme.Or(env.State.Theme.Colors) == nil {
			fill = "\x1b[7m"
		} else {
			bg := theme.BrandFill
			fill = render.BG(bg.R, bg.G, bg.B) + render.FG(12, 12, 12)
		}
		b.WriteString(fill)
	}
	for _, s := range segs {
		if used >= w {
			break
		}
		t := s.text
		if render.Width(t) > w-used {
			t = render.Truncate(t, w-used)
		}
		used += render.Width(t)
		style := ""
		if s.bold || selected {
			style += render.Bold
		}
		if c, ok := tokRGB(env, noColor, s.tok); ok {
			switch {
			case !selected:
				style += render.FG(c.R, c.G, c.B)
			case s.tok == "text-weaker":
				// On the fill the empty bars are light and the rest is dark.
				style += render.FG(255, 196, 182)
			}
		}
		if style == "" {
			// A raw segment may end with its own reset; the fill goes on.
			b.WriteString(t + fill)
			continue
		}
		b.WriteString(style + t + render.Reset + fill)
	}
	if used < w {
		b.WriteString(strings.Repeat(" ", w-used))
	}
	b.WriteString(render.Reset)
	return b.String()
}

// segsWidth is the width of the segments.
func segsWidth(segs []seg) int {
	n := 0
	for _, s := range segs {
		n += render.Width(s.text)
	}
	return n
}

// severityBars is the bar icon of a severity: more filled bars for a higher
// severity.
func severityBars(sev string) []seg {
	n := map[string]int{"critical": 4, "high": 3, "medium": 2, "low": 1}[strings.ToLower(sev)]
	bars := []rune("▂▄▆█")
	tok := SeverityToken(sev)
	return []seg{{text: string(bars[:n]), tok: tok}, {text: string(bars[n:]), tok: "text-weaker"}}
}

// statusGlyph is the glyph and color of a finding status.
func statusGlyph(s string) (string, theme.Token) {
	switch s {
	case "in_progress":
		return "◐", tokWarning
	case "resolved":
		return "●", "success"
	case "completed":
		return "✓", "success"
	case "ignored":
		return "⊘", tokWeak
	case "accepted_risk":
		return "◇", tokInfo
	}
	return "○", tokWeak
}

// ShortFindingID is the display id such as `F-D07691`: the first six letters
// or digits of the id after any `prefix_`, as the Web_App shows it.
func ShortFindingID(id string) string {
	if i := strings.IndexByte(id, '_'); i >= 0 {
		id = id[i+1:]
	}
	var b strings.Builder
	for _, r := range id {
		if b.Len() == 6 {
			break
		}
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	if b.Len() == 0 {
		return "F-?"
	}
	return "F-" + b.String()
}

// ShortAge is a compact age such as `now`, `5m`, `3h`, `4d`, `1w`, `2mo` or
// `1y`; empty for a time that cannot be read.
func ShortAge(iso string, now time.Time) string {
	at, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	min := int(now.Sub(at).Minutes())
	switch {
	case min < 1:
		return "now"
	case min < 60:
		return strconv.Itoa(min) + "m"
	case min < 60*24:
		return strconv.Itoa(min/60) + "h"
	}
	days := min / (60 * 24)
	switch {
	case days < 7:
		return strconv.Itoa(days) + "d"
	case days < 30:
		return strconv.Itoa(days/7) + "w"
	case days < 365:
		return strconv.Itoa(days/30) + "mo"
	}
	return strconv.Itoa(days/365) + "y"
}

// findingWhere is the location of a finding: file:line, or the asset.
func findingWhere(f api.Finding) string {
	if f.File != "" {
		if f.StartLine > 0 {
			return f.File + ":" + strconv.Itoa(f.StartLine)
		}
		return f.File
	}
	return f.AssetID
}

// findingRemediation is the "How to fix" text in the details of a finding.
func findingRemediation(f api.Finding) string {
	if len(f.Details) == 0 {
		return ""
	}
	var d map[string]any
	if json.Unmarshal(f.Details, &d) != nil {
		return ""
	}
	for _, k := range []string{"remediation", "resolution", "fixed_version"} {
		if s, ok := d[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// groupGlyph is the glyph and color of a group header.
func (v *Findings) groupGlyph(key string) (string, theme.Token) {
	switch v.group {
	case GroupStatus:
		return statusGlyph(key)
	case GroupSeverity:
		return "●", SeverityToken(key)
	}
	return "", ""
}

// rowSegs draws one finding row in w cells. narrow drops the location column.
func (v *Findings) rowSegs(env app.Env, f api.Finding, w int, narrow bool) []seg {
	glyph, gtok := statusGlyph(f.Status)
	if v.status[f.ID] {
		glyph, gtok = "◌", tokWeak
	}
	left := append([]seg{{text: " "}}, severityBars(f.Severity)...)
	left = append(left, seg{text: "  " + padRight(ShortFindingID(f.ID), 8), tok: tokWeak}, seg{text: " " + glyph + " ", tok: gtok})

	// The right columns, the first dropped first while the title has no room.
	var cols [][]seg
	if where := findingWhere(f); where != "" && !narrow {
		cols = append(cols, []seg{{text: "  " + truncLeft(where, 34), tok: tokWeak}})
	}
	if tag := firstNonEmpty(f.Category, f.RuleID); tag != "" {
		n := 22
		if w < 90 {
			n = 14
		}
		cols = append(cols, []seg{{text: "  "}, {text: "[" + render.Truncate(tag, n) + "]", tok: tokWeak}})
	}
	cols = append(cols, []seg{{text: " " + padLeft(ShortAge(f.LastSeen, env.Now), 3) + " ", tok: tokWeak}})
	var right []seg
	for len(cols) > 0 {
		right = nil
		for _, c := range cols {
			right = append(right, c...)
		}
		if len(cols) == 1 || w-segsWidth(left)-segsWidth(right) >= 20 {
			break
		}
		cols = cols[1:]
	}
	title := f.Title
	if v.status[f.ID] {
		title += " (saving...)"
	}
	room := max(w-segsWidth(left)-segsWidth(right), 1)
	title = render.Truncate(title, room)
	mid := seg{text: title + strings.Repeat(" ", max(room-render.Width(title), 0)), tok: "text-strong"}
	out := append(left, mid)
	return append(out, right...)
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// truncLeft keeps the end of s (the file name of a path) within n cells.
func truncLeft(s string, n int) string {
	if render.Width(s) <= n {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && render.Width(string(r))+1 > n {
		r = r[1:]
	}
	return "…" + string(r)
}

func padRight(s string, n int) string { return s + strings.Repeat(" ", max(n-render.Width(s), 0)) }
func padLeft(s string, n int) string  { return strings.Repeat(" ", max(n-render.Width(s), 0)) + s }

// headSegs draws a group header such as `▾ ○ Open 115`.
func (v *Findings) headSegs(g FindingGroup) []seg {
	glyph, tok := v.groupGlyph(g.Key)
	out := []seg{{text: " ▾ ", tok: tokWeak}}
	if glyph != "" {
		out = append(out, seg{text: glyph + " ", tok: tok})
	}
	return append(out, seg{text: g.Label, bold: true, tok: "text-strong"}, seg{text: " " + strconv.Itoa(len(g.Rows)), tok: tokWeak})
}

// findingByID returns the loaded finding with the id.
func (v *Findings) findingByID(id string) (api.Finding, bool) {
	for _, f := range v.items {
		if f.ID == id {
			return f, true
		}
	}
	return api.Finding{}, false
}

// renderList draws the list rows in w cells and room rows from v.top.
func (v *Findings) renderList(env app.Env, rows []line, w, room int, narrow bool) []string {
	groups := map[int]FindingGroup{}
	gi := 0
	gs := GroupFindings(v.shown(), v.group)
	for i, r := range v.refs {
		if r.kind == refHead && gi < len(gs) {
			groups[i] = gs[gi]
			gi++
		}
	}
	if v.sel < v.top {
		v.top = v.sel
	}
	if v.sel >= v.top+room {
		v.top = v.sel - room + 1
	}
	v.top = max(min(v.top, len(rows)-room), 0)
	var out []string
	for i := v.top; i < len(rows) && len(out) < room; i++ {
		r := v.refs[i]
		sel := i == v.sel && !rows[i].Head
		switch r.kind {
		case refHead:
			out = append(out, drawSegs(env, v.opts.NoColor, v.headSegs(groups[i]), w, false))
		case refFinding:
			f, _ := v.findingByID(r.id)
			out = append(out, drawSegs(env, v.opts.NoColor, v.rowSegs(env, f, w, narrow), w, sel))
		case refDetail:
			out = append(out, drawSegs(env, v.opts.NoColor, []seg{{text: "      " + rows[i].Text, tok: tokWeak}}, w, false))
		case refMore:
			out = append(out, drawSegs(env, v.opts.NoColor, []seg{{text: "   " + rows[i].Text, tok: tokWeak}}, w, sel))
		}
	}
	return out
}

// pane draws the detail pane of the selected finding in w cells.
func (v *Findings) pane(env app.Env, w int) []string {
	nc := v.opts.NoColor
	p := func(tok theme.Token, s string) string { return paint(env, nc, tok, s) }
	bold := func(s string) string { return render.Bold + s + render.Reset }
	f, ok := v.findingByID(v.selectedID())
	if !ok {
		return []string{"", p(tokWeak, "Select a finding to see its details.")}
	}
	inner := max(w-2, 10)
	var out []string
	wrap := func(s string, tok theme.Token) {
		for _, l := range render.Wrap(s, inner) {
			out = append(out, p(tok, l))
		}
	}
	section := func(name string) {
		out = append(out, "", bold(p("text-strong", name)))
	}
	for _, l := range render.Wrap(f.Title, inner) {
		out = append(out, bold(p("text-strong", l)))
	}
	glyph, gtok := statusGlyph(f.Status)
	sev := strings.ToUpper(f.Severity[:min(1, len(f.Severity))]) + strings.ToLower(f.Severity[min(1, len(f.Severity)):])
	out = append(out, p(SeverityToken(f.Severity), "["+sev+"]")+" "+p(gtok, "["+glyph+" "+StatusLabel(f.Status)+"]"))
	// The actions: Fix on its own line in the primary color, then the
	// status actions. Each is a click target (v.btns, pane coordinates).
	v.btns = v.btns[:0]
	out = append(out, "")
	x, row := 0, ""
	for i, a := range findingActs(f) {
		label := a.glyph + " " + a.label
		tok := theme.Token("text-base")
		if i == 0 {
			tok = "primary"
			label = "[" + label + "]"
		}
		cell := label + " " + a.key
		if i == 1 || x > 0 && x+render.Width(cell) > inner {
			out = append(out, row)
			x, row = 0, ""
		}
		if x > 0 {
			row += "   "
			x += 3
		}
		v.btns = append(v.btns, paneBtn{y: len(out), x0: x, x1: x + render.Width(cell), key: a.key})
		row += render.Bold + p(tok, label) + render.Reset + " " + p(tokWeak, a.key)
		x += render.Width(cell)
	}
	out = append(out, row)
	if d := strings.TrimSpace(f.Description); d != "" {
		out = append(out, "")
		wrap(d, "")
	}
	if fix := findingRemediation(f); fix != "" {
		section("How to fix")
		wrap(fix, "")
	}
	title := "Evidence"
	if len(f.Evidence) > 1 {
		title += " (" + strconv.Itoa(len(f.Evidence)) + ")"
	}
	section(title)
	if len(f.Evidence) == 0 {
		if f.File != "" {
			out = append(out, p(tokInfo, truncLeft(findingWhere(f), inner)))
		} else {
			out = append(out, p(tokWeak, "No evidence recorded."))
		}
	}
	for i, e := range f.Evidence {
		if i == 3 {
			out = append(out, p(tokWeak, "+"+strconv.Itoa(len(f.Evidence)-3)+" more"))
			break
		}
		ref := e.Ref
		if e.Line > 0 {
			ref += ":" + strconv.Itoa(e.Line)
		}
		out = append(out, p(tokInfo, truncLeft(ref, inner)))
		if ex := strings.TrimRight(e.Excerpt, "\n"); ex != "" {
			bw := max(inner-2, 4)
			edge := func(s string) string { return p("border-weak-base", s) }
			out = append(out, edge("╭"+strings.Repeat("─", bw)+"╮"))
			lines := strings.Split(ex, "\n")
			for j, l := range lines {
				if j == 4 {
					l = "…"
				}
				l = render.Truncate(strings.ReplaceAll(l, "\t", "  "), bw-2)
				out = append(out, edge("│")+" "+l+strings.Repeat(" ", max(bw-2-render.Width(l), 0))+" "+edge("│"))
				if j == 4 {
					break
				}
			}
			out = append(out, edge("╰"+strings.Repeat("─", bw)+"╯"))
		}
	}
	section("Details")
	kind := f.Type
	if f.Category != "" {
		kind = strings.TrimPrefix(kind+" · "+f.Category, " · ")
	}
	found := ""
	if f.Occurrences > 0 {
		found = strconv.Itoa(f.Occurrences) + " time"
		if f.Occurrences != 1 {
			found += "s"
		}
	}
	for _, kv := range [][2]string{{"Rule", f.RuleID}, {"Type", kind}, {"Project", f.AssetID}, {"Source", f.Source},
		{"Found", found}, {"First seen", longDate(f.FirstSeen)}, {"Last seen", longDate(f.LastSeen)}} {
		if kv[1] == "" {
			continue
		}
		out = append(out, p(tokWeak, padRight(kv[0], 12))+render.Truncate(kv[1], max(inner-12, 4)))
	}
	return out
}

// paneBtn is a click target in the detail pane: row y, cells x0 to x1.
type paneBtn struct {
	y, x0, x1 int
	key       string
}

// longDate formats an RFC 3339 time as `Dec 23, 2026 16:10`.
func longDate(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	return t.Format("Jan 2, 2006 15:04")
}

// renderPage draws the whole page.
func (v *Findings) renderPage(env app.Env, w, h int, rows []line, status []string, hint string) []string {
	nc := v.opts.NoColor
	p := func(tok theme.Token, s string) string { return paint(env, nc, tok, s) }
	counts := map[string]int{}
	for _, f := range v.items {
		counts[strings.ToLower(f.Severity)]++
	}
	total := strconv.Itoa(len(v.items))
	out := []string{render.Truncate(render.Bold+p("text-strong", v.title)+render.Reset+p(tokWeak, "  "+total+" findings"), w)}
	var sum []string
	for _, s := range severities {
		sum = append(sum, p(SeverityToken(s), "●")+" "+s+" "+p(tokWeak, strconv.Itoa(counts[s])))
	}
	out = append(out, render.Truncate(strings.Join(sum, "   "), w), p(tokWeak, render.Truncate(v.filterHead(), w)),
		p("border-weak-base", strings.Repeat("─", max(w, 0))))

	var foot []string
	for _, st := range status {
		foot = append(foot, paintFailure(env, nc, render.Truncate(st, w)))
	}
	if v.note != "" {
		tok := theme.Token("")
		if v.noteE {
			tok = tokError
		}
		foot = append(foot, p(tok, render.Truncate(v.note, w)))
	}
	foot = append(foot, p(tokWeak, render.Truncate(hint, w)))
	room := max(h-len(out)-len(foot), 1)
	v.listY = len(out)

	listW, paneW := w, 0
	if v.wide {
		paneW = min(max(w*42/100, 44), 72)
		listW = w - paneW - 1
	}
	v.listW = listW
	list := v.renderList(env, rows, listW, room, v.wide)
	if v.wide {
		pane := v.pane(env, paneW-1)
		bar := p("border-weak-base", "│")
		for i := 0; i < room; i++ {
			l := strings.Repeat(" ", listW)
			if i < len(list) {
				l = list[i]
			}
			r := ""
			if i < len(pane) {
				r = " " + render.Truncate(pane[i], paneW-1)
			}
			out = append(out, l+bar+r)
		}
	} else {
		out = append(out, list...)
	}
	for len(out) < h-len(foot) {
		out = append(out, "")
	}
	out = append(out, foot...)
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// Mouse implements app.MouseView: a click selects a row (a second click
// opens it), the wheel moves the selection.
func (v *Findings) Mouse(env app.Env, m dialogs.Mouse) app.Outcome {
	v.setup()
	rows := v.rows()
	if m.Wheel != 0 {
		d := 1
		if m.Wheel < 0 {
			d = -1
		}
		v.step(rows, d)
		return app.Outcome{}
	}
	if !m.Release || m.Y < v.listY {
		return app.Outcome{}
	}
	if m.X >= v.listW {
		// The pane starts after the bar and one space.
		px, py := m.X-v.listW-2, m.Y-v.listY
		for _, b := range v.btns {
			if v.wide && py == b.y && px >= b.x0 && px < b.x1 {
				return v.runAct(env, b.key)
			}
		}
		return app.Outcome{}
	}
	i := v.top + m.Y - v.listY
	if i >= len(rows) || rows[i].Head {
		return app.Outcome{}
	}
	switch r := v.refs[i]; {
	case i == v.sel && r.kind == refFinding && !v.wide:
		v.open[r.id] = !v.open[r.id]
	case r.kind == refMore:
		v.sel = i
		return v.loadMore()
	default:
		v.sel = i
	}
	return app.Outcome{}
}
