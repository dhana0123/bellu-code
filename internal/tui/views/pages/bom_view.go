package pages

import (
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// On a wide terminal the BOM page draws like the Web_App: the tabs with the
// component count and the search, the component list on the left and the
// selected component's details on the right.

// bomIcon is the mark of a component by its ecosystem or type.
func bomIcon(c BOMComponent) string {
	switch strings.ToLower(c.Ecosystem) {
	case "cargo":
		return "⚙"
	case "npm":
		return "⬢"
	case "golang", "go":
		return "◆"
	case "pypi":
		return "◈"
	case "github":
		return "◉"
	case "huggingface":
		return "☺"
	}
	switch strings.ToLower(c.Type) {
	case "model":
		return "◎"
	case "dataset":
		return "▤"
	case "service", "provider":
		return "☁"
	}
	return "◇"
}

// shortGroup shortens an asset id such as `repository:9615cac8d02f…` in a
// group heading.
func shortGroup(g string) string {
	if i := strings.Index(g, ":"); i > 0 {
		rest := g[i+1:]
		if j := strings.Index(rest, "  "); j > 12 {
			return g[:i+1] + rest[:12] + "…" + rest[j:]
		}
	}
	return g
}

// renderWide draws the page with the details pane.
func (v *BOM) renderWide(env app.Env, w, h int, status []string, gaps []api.BOMGap) []string {
	nc := v.opts.NoColor
	p := func(tok theme.Token, s string) string { return paint(env, nc, tok, s) }
	v.wide = true
	list := v.shown()
	if v.csel >= len(list) {
		v.csel = len(list) - 1
	}
	v.csel = max(v.csel, 0)

	// Tab row: the active tab bold in the primary color with the bar mark.
	var tabs strings.Builder
	v.tabX = v.tabX[:0]
	x := 0
	for i, t := range bomTabs {
		if i > 0 {
			tabs.WriteString(p("border-weak-base", " │ "))
			x += 3
		}
		label := " " + t.label + " "
		if i == v.tab {
			tabs.WriteString(p("primary", "▎") + render.Bold + p("primary", t.label) + render.Reset + " ")
		} else {
			tabs.WriteString(p(tokWeak, label))
		}
		v.tabX = append(v.tabX, [2]int{x, x + render.Width(label)})
		x += render.Width(label)
	}
	count := strconv.Itoa(len(list)) + " components"
	search := "⌕ " + v.search
	if v.search == "" {
		search = "⌕ / search"
	}
	tabRow := tabs.String() + "   " + p(tokWeak, count) + "   " + p(tokWeak, search)
	out := []string{render.Truncate(render.Bold+p("text-strong", v.title)+render.Reset, w), render.Truncate(tabRow, w)}
	for _, g := range gaps {
		out = append(out, p(tokWeak, render.Truncate("incomplete: "+g.Provider+" ("+g.Cause+")", w)))
	}
	out = append(out, p("border-weak-base", strings.Repeat("─", max(w, 0))))

	var foot []string
	for _, st := range status {
		foot = append(foot, paintFailure(env, nc, render.Truncate(st, w)))
	}
	foot = append(foot, p(tokWeak, render.Truncate("↑↓ select  ←→ tab  / search  r reload  esc back", w)))
	room := max(h-len(out)-len(foot), 1)
	v.listY = len(out)

	paneW := min(max(w*42/100, 44), 72)
	lw := w - paneW - 1
	v.listW = lw

	// List rows: a heading per group, then its components.
	type row struct {
		head string
		comp int
	}
	var rows []row
	group, started := "", false
	selRow := 0
	for i, c := range list {
		if !started || c.Group != group {
			group, started = c.Group, true
			rows = append(rows, row{head: c.Group, comp: -1})
		}
		if c.Name == "" {
			continue
		}
		if i == v.csel {
			selRow = len(rows)
		}
		rows = append(rows, row{comp: i})
	}
	if selRow < v.top {
		v.top = selRow
	}
	if selRow >= v.top+room {
		v.top = selRow - room + 1
	}
	v.top = max(min(v.top, len(rows)-room), 0)
	v.rowComp = v.rowComp[:0]
	var left []string
	for i := v.top; i < len(rows) && len(left) < room; i++ {
		r := rows[i]
		v.rowComp = append(v.rowComp, r.comp)
		if r.comp < 0 {
			left = append(left, drawSegs(env, nc, []seg{{text: " " + shortGroup(r.head), tok: tokWeak, bold: true}}, lw, false))
			continue
		}
		c := list[r.comp]
		right := []seg{{text: "  " + c.Version, tok: tokWeak}, {text: "  " + padLeft(c.Ecosystem, 8) + " ", tok: tokWeak}}
		segs := []seg{{text: "  " + bomIcon(c) + " ", tok: tokWeak}}
		room := max(lw-segsWidth(segs)-segsWidth(right), 4)
		name := render.Truncate(c.Name, room)
		segs = append(segs, seg{text: padRight(name, room), tok: "text-strong"})
		left = append(left, drawSegs(env, nc, append(segs, right...), lw, r.comp == v.csel))
	}
	pane := v.bomPane(env, list[v.csel], paneW-1)
	edge := p("border-weak-base", "│")
	for i := 0; i < room; i++ {
		l := strings.Repeat(" ", lw)
		if i < len(left) {
			l = left[i]
		}
		r := ""
		if i < len(pane) {
			r = " " + render.Truncate(pane[i], paneW-1)
		}
		out = append(out, l+edge+r)
	}
	out = append(out, foot...)
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// bomPane draws the details of one component in w cells, as the Web_App BOM
// dock: the name and version, the ecosystem, relationship, type, license and
// package URL, the findings, and where it was found.
func (v *BOM) bomPane(env app.Env, c BOMComponent, w int) []string {
	nc := v.opts.NoColor
	p := func(tok theme.Token, s string) string { return paint(env, nc, tok, s) }
	inner := max(w-1, 10)
	title := render.Bold + p("text-strong", bomIcon(c)+" "+c.Name) + render.Reset
	if c.Version != "" {
		title += "  " + p(tokWeak, "[") + p("text-strong", c.Version) + p(tokWeak, "]")
	}
	out := []string{render.Truncate(title, inner), p("border-weak-base", strings.Repeat("─", inner))}
	kv := func(k, val string) {
		if val != "" {
			out = append(out, p(tokWeak, padRight(k, 14))+render.Truncate(val, max(inner-14, 4)))
		}
	}
	kv("Ecosystem", c.Ecosystem)
	if rel := c.Properties["bellu-scan:relationship"]; rel != "" {
		mark := "↳ "
		if rel == "direct" {
			mark = "● "
		}
		kv("Relationship", mark+rel)
	}
	kv("Type", c.Type)
	lic := "Unknown"
	if len(c.Licenses) > 0 {
		lic = strings.Join(c.Licenses, ", ")
	}
	kv("License", "["+lic+"]")
	kv("Package URL", c.Purl)
	if v.tab > 0 || len(c.Findings) > 0 {
		out = append(out, "", render.Bold+p("text-strong", "Findings")+render.Reset)
		if len(c.Findings) == 0 {
			out = append(out, p(tokWeak, "No findings for this component."))
		}
		for _, f := range c.Findings {
			for i, l := range render.Wrap(strings.ToUpper(f.Severity)+"  "+f.Rule+"  "+f.Message, inner) {
				if i == 0 {
					out = append(out, p(SeverityToken(f.Severity), l))
				} else {
					out = append(out, l)
				}
			}
		}
	}
	out = append(out, "", render.Bold+p("text-strong", "▾ Found in ("+strconv.Itoa(len(c.Locations))+")")+render.Reset)
	if len(c.Locations) == 0 {
		out = append(out, p(tokWeak, "No location recorded."))
	}
	for _, l := range c.Locations {
		out = append(out, p(tokInfo, truncLeft(l, inner)))
	}
	return out
}

// Mouse implements app.MouseView: a click on a tab shows it, a click on a
// component selects it, the wheel moves the selection.
func (v *BOM) Mouse(_ app.Env, m dialogs.Mouse) app.Outcome {
	v.setup()
	if m.Wheel != 0 {
		d := 1
		if m.Wheel < 0 {
			d = -1
		}
		v.move(d)
		return app.Outcome{}
	}
	if !m.Release || !v.wide {
		return app.Outcome{}
	}
	if m.Y == 1 {
		for i, t := range v.tabX {
			if m.X >= t[0] && m.X < t[1] && i != v.tab {
				return v.switchTab(i - v.tab)
			}
		}
		return app.Outcome{}
	}
	if m.X >= v.listW || m.Y < v.listY {
		return app.Outcome{}
	}
	if i := m.Y - v.listY; i < len(v.rowComp) && v.rowComp[i] >= 0 {
		v.csel = v.rowComp[i]
	}
	return app.Outcome{}
}
