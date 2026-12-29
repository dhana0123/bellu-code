package pages

import (
	"path/filepath"
	"strconv"
	"strings"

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

// scanState is the state text and token of a project.
func (v *Scanners) scanState(r api.ScanRoot) (string, theme.Token) {
	if p := v.prog[r.Path]; p != nil && !p.Done {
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
		return "Scanned", "success"
	}
	return strings.ToUpper(r.Status[:1]) + r.Status[1:], tokWeak
}

// percentOf is the progress of a running project, -1 when it is not running.
func (v *Scanners) percentOf(r api.ScanRoot) int {
	if p := v.prog[r.Path]; p != nil && !p.Done {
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
	if v.percentOf(r) >= 0 || r.Error != "" {
		caret = "▾"
	}
	name := padRight(filepath.Base(r.Path), v.nameW())
	left := []seg{{text: " " + caret + " ", tok: tokWeak}, {text: "■", tok: projectTileTone(r.Path)}, {text: " "},
		{text: name, tok: "text-strong", bold: true}}
	state, stok := v.scanState(r)
	left = append(left, seg{text: "  "}, seg{text: padRight(state, 12), tok: stok})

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
	if room > 6 {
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

// progressSegs draws the bar and the last event under a running project.
func (v *Scanners) progressSegs(r api.ScanRoot, w int) []seg {
	if r.Error != "" && v.percentOf(r) < 0 {
		return []seg{{text: "     " + r.Error, tok: tokError}}
	}
	pct := v.percentOf(r)
	bw := min(max(w/3, 10), 40)
	fill := bw * pct / 100
	out := []seg{{text: "     "}, {text: strings.Repeat("━", fill), tok: "primary"}, {text: strings.Repeat("━", bw-fill), tok: "border-weak-base"}}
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
	foot = append(foot, p(tokWeak, render.Truncate(hint, w)))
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
	for i := v.top; i < len(rows) && i < v.top+room; i++ {
		r := v.refs[i]
		sel := i == v.sel && !rows[i].Head
		var segs []seg
		switch r.kind {
		case scanHead:
			segs = []seg{{text: " " + rows[i].Text, tok: tokWeak, bold: true}}
		case scanScanner:
			segs = scannerSegs(v.data.Scanners.Items[r.i], w)
		case scanProject:
			segs = v.projectSegs(v.data.Roots.Items[r.i], i, w)
		case scanProgressRow:
			segs = v.progressSegs(v.data.Roots.Items[r.i], w)
		case scanBlank:
		}
		out = append(out, drawSegs(env, nc, segs, w, sel))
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
	return app.Outcome{}
}
