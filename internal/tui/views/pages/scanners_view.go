package pages

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// The Scanners page draws like the Web_App scanners list: a row per project
// with its tile, name, scan state, finding count, auto-scan switch and Scan
// button, a progress bar under a running scan, then the scanners.

// projectTileTones are the tile colors of the projects, picked by the path.
var projectTileTones = []theme.Token{"primary", "success", "info", "warning"}

func projectTileTone(path string) theme.Token {
	h := uint32(0)
	for _, c := range path {
		h = h*31 + uint32(c)
	}
	return projectTileTones[h%uint32(len(projectTileTones))]
}

// cube is the isometric block of a project in its tile color, two cells wide;
// a square and a space without color.
func (v *Scanners) cube(path string) string {
	if c, ok := tokRGB(v.env, v.opts.NoColor, projectTileTone(path)); ok {
		return render.IsoCube(c)
	}
	return "■ "
}

// scanState is the state text and token of a project.
func (v *Scanners) scanState(r api.ScanRoot) (string, theme.Token) {
	if p := v.prog[r.Path]; p != nil && !p.Done && !p.LogOnly {
		if p.Percent >= 0 {
			return "Running " + strconv.Itoa(p.Percent) + "%", tokWarning
		}
		return "Running", tokWarning
	}
	switch strings.ToLower(r.Status) {
	case "running", "scanning", "queued":
		s := "Running"
		if r.Status == "queued" {
			s = "Queued"
		}
		if r.Percent != nil {
			s += " " + strconv.Itoa(*r.Percent) + "%"
		}
		return s, tokWarning
	case "failed", "error":
		return "Failed", tokError
	case "idle":
		return "Idle", tokWeak
	case "", "never":
		return "Not scanned", tokWeak
	case "succeeded", "completed", "done":
		if d := shortDate(r.EndedAt); d != "" {
			return "Done " + d, "success"
		}
		return "Done", "success"
	}
	return strings.ToUpper(r.Status[:1]) + r.Status[1:], tokWeak
}

// percentOf is the progress of a running project, -1 when it is not running.
func (v *Scanners) percentOf(r api.ScanRoot) int {
	if p := v.prog[r.Path]; p != nil && !p.Done && !p.LogOnly {
		return max(p.Percent, 0)
	}
	if r.Percent != nil && (r.Status == "running" || r.Status == "scanning") {
		return *r.Percent
	}
	return -1
}

func findingTotal(m map[string]int) int {
	n := 0
	for _, c := range m {
		n += c
	}
	return n
}

// nameW is the width of the project name column.
func (v *Scanners) nameW() int {
	n := 8
	for _, r := range v.data.Roots.Items {
		n = max(n, render.Width(filepath.Base(r.Path)))
	}
	return min(n, 32)
}

// engineInfo are the names and descriptions of the scanner kinds, as the
// Web_App lists the engines of bellu-scan.
var engineInfo = map[string][2]string{
	"secret":              {"Secrets", "API keys, tokens and passwords in files and git history."},
	"misconfiguration":    {"Infrastructure as code", "Misconfigurations in Terraform, Kubernetes and Docker."},
	"crypto":              {"Cryptography", "Weak algorithms, keys and certificates."},
	"vulnerability":       {"Vulnerabilities", "Known CVEs in the project's dependencies."},
	"sbom":                {"SBOM", "Inventory of packages and their licenses."},
	"ai_inventory":        {"AI", "Models, prompts and agent configuration."},
	"code":                {"Code analysis", "Data-flow analysis (SAST) of the source code."},
	"data_classification": {"Data classification", "Personal and sensitive data in the code."},
	"posture":             {"Posture", "Security settings of the cloud and the platform."},
}

// scanBtn is a click target of a project row: cells x0 to x1 of list row i.
type scanBtn struct {
	i, x0, x1 int
	key       string
}

// projectSegs draws a project row in w cells and records its buttons.
func (v *Scanners) projectSegs(r api.ScanRoot, row, w int) []seg {
	caret := "▸"
	if v.open[r.Path] {
		caret = "▾"
	}
	name := padRight(filepath.Base(r.Path), v.nameW())
	left := []seg{{text: " " + caret + " ", tok: tokWeak}, {text: v.cube(r.Path)}, {text: " "},
		{text: name, tok: "text-strong", bold: true}}
	state, stok := v.scanState(r)
	left = append(left, seg{text: "  "}, seg{text: padRight(state, 16), tok: stok})

	running := v.active[r.Path] != "" || v.percentOf(r) >= 0
	btn := "[⟳ Scan]"
	key := "s"
	if running {
		btn, key = "[■ Cancel]", "c"
	}
	auto, atok := "○ Auto", theme.Token(tokWeak)
	if r.AutoScan {
		auto, atok = "● Auto", "success"
	}
	count := strconv.Itoa(findingTotal(r.Severity))
	ctok := theme.Token(tokWeak)
	if top := topSeverity(r.Severity); top != "" {
		ctok = SeverityToken(top)
	}
	right := []seg{{text: "  "}, {text: " " + count + " ", tok: ctok}, {text: "   "}, {text: auto, tok: atok}, {text: "   "},
		{text: btn, tok: "primary", bold: true}, {text: " "}}
	// The path fills the room between the state and the right columns.
	room := w - segsWidth(left) - segsWidth(right)
	if room > 30 {
		path := truncLeft(r.Path, room-4)
		left = append(left, seg{text: "  " + path, tok: tokWeak})
	}
	pad := max(w-segsWidth(left)-segsWidth(right), 0)
	left = append(left, seg{text: strings.Repeat(" ", pad)})
	x := segsWidth(left) + segsWidth(right[:3])
	v.btns = append(v.btns, scanBtn{i: row, x0: x, x1: x + render.Width(auto), key: "a"})
	x += render.Width(auto) + 3
	v.btns = append(v.btns, scanBtn{i: row, x0: x, x1: x + render.Width(btn), key: key})
	return append(left, right...)
}

// bar is a progress bar of n cells at pct percent; pct < 0 is an empty bar.
func bar(n, pct int) []seg {
	fill := 0
	if pct > 0 {
		fill = min(n*pct/100, n)
	}
	return []seg{{text: strings.Repeat("━", fill), tok: "primary"}, {text: strings.Repeat("━", n-fill), tok: "border-weak-base"}}
}

// pickedSegs draws the line over the engine picker: the progress bar, how
// many engines are checked and the estimate of the checked ones.
func (v *Scanners) pickedSegs(r api.ScanRoot, w int) []seg {
	avail := availableEngines(v.data.Scanners, v.data.Roots.Available)
	sel := v.selected(r.Path, avail)
	total := 0
	for _, e := range sel {
		total += estimateMS(e, r)
	}
	right := strconv.Itoa(len(sel)) + " of " + strconv.Itoa(len(avail)) + " selected   ⏱ " + formatMS(total) + " total "
	if len(avail) == 0 {
		right = "bellu-scan is not available "
	}
	bw := max(w-5-render.Width(right)-3, 6)
	out := append([]seg{{text: "     "}}, bar(bw, v.percentOf(r))...)
	return append(out, seg{text: "   "}, seg{text: right, tok: tokWeak})
}

// engineSegs draws one engine of the picker: the check box, the name, the
// description, and the estimate or the state of the running scan.
func (v *Scanners) engineSegs(r api.ScanRoot, engine string, w int, sel bool) []seg {
	avail := availableEngines(v.data.Scanners, v.data.Roots.Available)
	on := contains(v.selected(r.Path, avail), engine)
	name := engineName[engine]
	tag := ""
	if engine == "code" {
		tag = " slow"
	}
	right, rtok := formatMS(estimateMS(engine, r)), theme.Token(tokWeak)
	switch v.engineRunState(r, engine) {
	case "running":
		right, rtok = "◌ Running", tokWarning
	case "ran":
		right, rtok = "● Done", "success"
	case "skipped":
		right, rtok = "Skipped", tokWeak
	case "failed":
		right, rtok = "✗ Failed", tokError
	}
	left := []seg{{text: "     "}, v.checkBox(on, sel), {text: " "}, {text: padRight(name, 23), tok: "text-strong"}}
	if tag != "" {
		left[len(left)-1].text = name
		left = append(left, seg{text: tag, tok: tokWarning}, seg{text: strings.Repeat(" ", max(23-render.Width(name+tag), 0))})
	}
	rs := []seg{{text: "  " + padLeft(right, 10) + " ", tok: rtok}}
	room := max(w-segsWidth(left)-segsWidth(rs), 0)
	d := render.Truncate(engineDesc[engine], room)
	left = append(left, seg{text: d + strings.Repeat(" ", max(room-render.Width(d), 0)), tok: tokWeak})
	return append(left, rs...)
}

// checkBox is a check box three cells wide: checked is a filled box with a
// check mark in the primary color, unchecked an empty gray box. On the
// selected row (the brand fill) a checked box is dark with the mark in the
// fill color. Without color it is `[x]` or `[ ]`.
func (v *Scanners) checkBox(on, selected bool) seg {
	if v.opts.NoColor || theme.Or(v.env.State.Theme.Colors) == nil {
		if on {
			return seg{text: "[x]"}
		}
		return seg{text: "[ ]"}
	}
	prof := theme.Profile{Theme: theme.Or(v.env.State.Theme.Colors), Mode: theme.Dark, Depth: theme.Truecolor}
	if v.env.State.Theme.Mode == "light" {
		prof.Mode = theme.Light
	}
	gray := render.TokenBGSGR(prof, "surface-raised-base-hover")
	switch {
	case on && selected:
		f := theme.BrandFill
		return seg{text: render.BG(12, 12, 12) + render.FG(f.R, f.G, f.B) + render.Bold + " ✓ " + render.Reset}
	case on:
		pr := render.TokenBGSGR(prof, "primary")
		return seg{text: pr + render.FG(12, 12, 12) + render.Bold + " ✓ " + render.Reset}
	case selected:
		return seg{text: render.BG(12, 12, 12) + "   " + render.Reset}
	}
	return seg{text: gray + "   " + render.Reset}
}

// shortDate is an RFC 3339 time as `12/20/2026`, "" when it cannot be read.
func shortDate(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	return t.Format("01/02/2006")
}

// progressSegs draws the bar and the last event under a running project.
func (v *Scanners) progressSegs(r api.ScanRoot, w int) []seg {
	if r.Error != "" && v.percentOf(r) < 0 {
		return []seg{{text: "     " + r.Error, tok: tokError}}
	}
	pct := v.percentOf(r)
	bw := min(max(w/3, 10), 40)
	out := append([]seg{{text: "     "}}, bar(bw, pct)...)
	if p := v.prog[r.Path]; p != nil && p.Last != "" {
		out = append(out, seg{text: "  " + p.Last, tok: tokWeak})
	}
	return out
}

// scannerSegs draws a scanner row: the engine name, its description and the
// state of its last run, in w cells.
func scannerSegs(s api.Scanner, w int) []seg {
	name, desc := s.Kind, s.Name+" "+s.Version
	if e, ok := engineInfo[s.Kind]; ok {
		name, desc = e[0], e[1]
	}
	last, tok := "Never run", theme.Token(tokWeak)
	if s.LastRun != nil {
		switch s.LastRun.Status {
		case "succeeded", "completed":
			last, tok = "✓ Ran", "success"
		case "failed":
			last, tok = "✗ Failed", tokError
		case "running", "queued":
			last, tok = "◌ "+strings.ToUpper(s.LastRun.Status[:1])+s.LastRun.Status[1:], tokWarning
		default:
			last = s.LastRun.Status
		}
	}
	right := []seg{{text: "  " + padLeft(last, 10) + " ", tok: tok}}
	left := []seg{{text: "   ◆ ", tok: "primary"}, {text: padRight(name, 24), tok: "text-strong", bold: true}}
	room := max(w-segsWidth(left)-segsWidth(right), 0)
	d := render.Truncate(desc, room)
	left = append(left, seg{text: d + strings.Repeat(" ", max(room-render.Width(d), 0)), tok: tokWeak})
	return append(left, right...)
}

// renderPage draws the page.
func (v *Scanners) renderPage(env app.Env, w, h int, rows []line, status []string, hint string) []string {
	v.env = env
	nc := v.opts.NoColor
	p := func(tok theme.Token, s string) string { return paint(env, nc, tok, s) }
	avail := p("success", "●") + " bellu-scan available"
	if !v.data.Roots.Available {
		avail = p(tokError, "●") + " bellu-scan not available"
	}
	n := strconv.Itoa(len(v.data.Roots.Items))
	out := []string{render.Truncate(render.Bold+p("text-strong", v.title)+render.Reset+p(tokWeak, "  "+n+" projects  ")+avail, w),
		p("border-weak-base", strings.Repeat("─", max(w, 0)))}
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
	foot = append(foot, hintBar(env, nc, hint, w))
	room := max(h-len(out)-len(foot), 1)
	v.listY = len(out)
	if v.sel < v.top {
		v.top = v.sel
	}
	if v.sel >= v.top+room {
		v.top = v.sel - room + 1
	}
	v.top = max(min(v.top, len(rows)-room), 0)
	v.btns = v.btns[:0]
	v.wide = w >= findingsPaneMin && len(v.data.Roots.Items) > 0
	lw := w
	if v.wide {
		lw = w - min(max(w*40/100, 44), 70) - 1
	}
	v.listW = lw
	var list []string
	for i := v.top; i < len(rows) && i < v.top+room; i++ {
		r := v.refs[i]
		sel := i == v.sel && !rows[i].Head
		var segs []seg
		switch r.kind {
		case scanHead:
			segs = []seg{{text: " " + rows[i].Text, tok: tokWeak, bold: true}}
		case scanScanner:
			segs = scannerSegs(v.data.Scanners.Items[r.i], lw)
		case scanProject:
			segs = v.projectSegs(v.data.Roots.Items[r.i], i, lw)
		case scanProgressRow:
			segs = v.progressSegs(v.data.Roots.Items[r.i], lw)
		case scanPicked:
			segs = v.pickedSegs(v.data.Roots.Items[r.i], lw)
		case scanEngine:
			segs = v.engineSegs(v.data.Roots.Items[r.i], r.engine, lw, sel)
		case scanBlank:
		}
		list = append(list, drawSegs(env, nc, segs, lw, sel))
	}
	if v.wide {
		pane := v.pane(env, w-lw-2, room)
		edge := p("border-weak-base", "│")
		for i := 0; i < room; i++ {
			l := strings.Repeat(" ", lw)
			if i < len(list) {
				l = list[i]
			}
			r := ""
			if i < len(pane) {
				r = " " + render.Truncate(pane[i], w-lw-2)
			}
			out = append(out, l+edge+r)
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

// Mouse implements app.MouseView: a click selects a row, a click on Auto or
// Scan (Cancel) runs it; the wheel moves the selection.
func (v *Scanners) Mouse(env app.Env, m dialogs.Mouse) app.Outcome {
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
	if v.wide && m.X >= v.listW {
		return app.Outcome{}
	}
	i := v.top + m.Y - v.listY
	if i >= len(rows) || rows[i].Head {
		return app.Outcome{}
	}
	v.sel = i
	for _, b := range v.btns {
		if b.i == i && m.X >= b.x0 && m.X < b.x1 {
			return v.Key(env, dialogs.Key{Text: b.key})
		}
	}
	// A click on a project opens or closes its engines; on an engine it
	// checks or unchecks it.
	if k := v.refs[i].kind; k == scanProject || k == scanEngine {
		return v.activate()
	}
	return app.Outcome{}
}

// paneRoot is the project the details pane shows: the one under the
// selection, else the first.
func (v *Scanners) paneRoot() (api.ScanRoot, bool) {
	if r, ok := v.project(); ok {
		return r, true
	}
	if len(v.data.Roots.Items) > 0 {
		return v.data.Roots.Items[0], true
	}
	return api.ScanRoot{}, false
}

// pane draws the details of a project in w cells, as the Web_App scan dock:
// the name and path, the state with the bar, the finding count, the engines of
// the last scan, its warnings, the versions, and the event log in a box.
func (v *Scanners) pane(env app.Env, w, h int) []string {
	nc := v.opts.NoColor
	p := func(tok theme.Token, s string) string { return paint(env, nc, tok, s) }
	r, ok := v.paneRoot()
	if !ok {
		return nil
	}
	inner := max(w-1, 10)
	state, stok := v.scanState(r)
	// The header: the big isometric block, and beside it the name, the path
	// and the state.
	head := []string{
		render.Bold + p("text-strong", render.Truncate(filepath.Base(r.Path)+" logs", inner-8)) + render.Reset,
		p(tokWeak, truncLeft(r.Path, inner-8)),
		p(stok, state),
	}
	var out []string
	if c, ok := tokRGB(env, nc, projectTileTone(r.Path)); ok {
		for i, l := range render.IsoCubeBig(c) {
			out = append(out, l+"  "+head[i])
		}
	} else {
		out = append(out, head...)
	}
	out = append(out, drawSegs(env, nc, bar(inner, max(v.percentOf(r), map[bool]int{true: 100, false: 0}[strings.HasPrefix(state, "Done")])), inner, false))
	if n := findingTotal(r.Severity); n > 0 || len(r.Severity) > 0 {
		var sev []string
		for _, s := range severities {
			if c := r.Severity[s]; c > 0 {
				sev = append(sev, p(SeverityToken(s), "●")+" "+strconv.Itoa(c)+" "+p(tokWeak, s))
			}
		}
		out = append(out, "", render.Bold+p("text-strong", strconv.Itoa(n)+" findings")+render.Reset+"  "+strings.Join(sev, "  "))
	}
	// Engines: the live state while a scan runs, else the last scan's.
	var eng []string
	live := v.prog[r.Path]
	for _, e := range r.Engines {
		st := e.Status
		if live != nil && !live.LogOnly && !live.Done {
			if s, ok := live.Engines[e.Name]; ok {
				st = s
			}
		}
		eng = append(eng, engineLine(env, nc, e.Name, st))
	}
	if len(r.Engines) == 0 && live != nil {
		for _, e := range scanEngines {
			if s, ok := live.Engines[e]; ok {
				eng = append(eng, engineLine(env, nc, e, s))
			}
		}
	}
	if len(eng) > 0 {
		out = append(out, "")
		out = append(out, eng...)
	}
	if len(r.Warnings) > 0 {
		out = append(out, "")
		for _, x := range r.Warnings {
			for _, l := range render.Wrap(x, inner) {
				out = append(out, p(tokWarning, l))
			}
		}
	}
	var ver []string
	for _, kv := range [][2]string{{"Tool", r.ToolVersion}, {"Rule pack", r.RulePackVersion}, {"Data source", r.DataSource}} {
		if kv[1] != "" {
			ver = append(ver, kv[0]+" "+kv[1])
		}
	}
	if len(ver) > 0 {
		out = append(out, "", p(tokWeak, render.Truncate(strings.Join(ver, " · "), inner)))
	}
	// The event log, newest at the bottom, in a box.
	log := v.logs[r.Path]
	edge := func(s string) string { return p("border-weak-base", s) }
	bw := max(inner-2, 4)
	out = append(out, "", edge("╭"+strings.Repeat("─", bw)+"╮"))
	if len(log) == 0 {
		msg := "No log yet. Press s to scan."
		if live != nil {
			msg = "Reading the log..."
		}
		out = append(out, edge("│")+" "+p(tokWeak, padRight(render.Truncate(msg, bw-2), bw-2))+" "+edge("│"))
	}
	var body []string
	for _, l := range log {
		for _, c := range render.Chunks(l, bw-2) {
			body = append(body, edge("│")+" "+p(tokWeak, padRight(c, bw-2))+" "+edge("│"))
		}
	}
	// The newest lines that fit above the closing edge.
	if room := h - len(out) - 1; len(body) > room {
		body = body[len(body)-max(room, 0):]
	}
	out = append(out, body...)
	return append(out, edge("╰"+strings.Repeat("─", bw)+"╯"))
}

// engineLine is one engine of the pane: a dot and the name with its state.
func engineLine(env app.Env, nc bool, engine, status string) string {
	name := engineName[engine]
	if name == "" {
		name = engine
	}
	label, tok := strings.ToUpper(status[:min(1, len(status))])+status[min(1, len(status)):], theme.Token(tokWeak)
	switch status {
	case "ran":
		label, tok = "Ran", "success"
	case "failed":
		label, tok = "Failed", tokError
	case "running":
		label, tok = "Running", tokWarning
	}
	return paint(env, nc, "text-strong", "● "+name) + "  " + paint(env, nc, tok, label)
}
