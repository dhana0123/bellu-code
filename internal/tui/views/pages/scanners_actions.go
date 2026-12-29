package pages

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// scanProgress is what the page knows of a running scan of one project.
type scanProgress struct {
	ID      string
	Percent int // -1 when the stream sent none yet
	Last    string
	After   uint64
	Rounds  int
	Done    bool
	Status  string
	// LogOnly marks a read of a finished scan's stream for its log.
	LogOnly bool
	// Engines is the state of each engine the stream reported: running, ran,
	// skipped or failed.
	Engines map[string]string
}

// maxLogLines bounds the log kept per project.
const maxLogLines = 400

// maxFollowRounds bounds the stream reads of one scan: 450 reads of at most 4
// seconds is half an hour.
const maxFollowRounds = 450

// Scanners is the Security Scanners page: the scanners of the Core and the
// projects they watch, with scan, cancel, auto-scan and scan root actions
// (Requirements 10.9 and 21.133 to 21.136).
type Scanners struct {
	base
	sec    section
	data   app.ScannersData
	prog   map[string]*scanProgress // by project path
	jobs   map[string]string        // scanner kind -> id of the job this page queued
	active map[string]string        // project path -> id of the scan this page started
	refs   []scanRef
	// Layout of the last render: first row shown, screen row of the list and
	// the buttons of the project rows.
	top, listY int
	btns       []scanBtn
	wide       bool // the details pane is shown
	listW      int
	open       map[string]bool     // project path -> engine picker shown
	choice     map[string][]string // project path -> checked engines, when changed
	logs       map[string][]string // project path -> event log lines
	logAsked   map[string]bool     // project path -> the log of its last scan was read
	env        app.Env             // of the render in progress
}

type scanRef struct {
	kind   scanRefKind
	i      int
	engine string // of a scanEngine row
}

type scanRefKind int

const (
	scanHead scanRefKind = iota
	scanScanner
	scanProject
	scanProgressRow // the bar under a running project
	scanBlank       // the gap between the sections
	scanPicked      // the bar and selected count over the engine picker
	scanEngine      // one engine of the picker
)

var (
	_ app.View        = (*Scanners)(nil)
	_ app.MessageView = (*Scanners)(nil)
)

func (v *Scanners) setup() {
	if v.prog == nil {
		v.prog, v.jobs, v.active = map[string]*scanProgress{}, map[string]string{}, map[string]string{}
		v.open, v.choice, v.logs, v.logAsked = map[string]bool{}, map[string][]string{}, map[string][]string{}, map[string]bool{}
	}
}

func (v *Scanners) layout() ([]line, []scanRef) {
	v.setup()
	var out []line
	var refs []scanRef
	add := func(l line, r scanRef) { out, refs = append(out, l), append(refs, r) }
	if len(v.data.Roots.Items) > 0 {
		add(line{Text: "Projects", Head: true}, scanRef{})
	}
	for i, r := range v.data.Roots.Items {
		state, _ := v.scanState(r)
		add(line{Text: filepath.Base(r.Path) + "  " + state}, scanRef{kind: scanProject, i: i})
		if v.open[r.Path] {
			add(line{Head: true}, scanRef{kind: scanPicked, i: i})
			for _, e := range availableEngines(v.data.Scanners, v.data.Roots.Available) {
				add(line{Text: engineName[e]}, scanRef{kind: scanEngine, i: i, engine: e})
			}
		} else if v.percentOf(r) >= 0 || r.Error != "" {
			add(line{Head: true}, scanRef{kind: scanProgressRow, i: i})
		}
	}
	if len(v.data.Scanners.Items) > 0 {
		if len(v.data.Roots.Items) > 0 {
			add(line{Head: true}, scanRef{kind: scanBlank})
		}
		add(line{Text: "Scanners", Head: true}, scanRef{})
	}
	for i, s := range v.data.Scanners.Items {
		add(line{Text: s.Name}, scanRef{kind: scanScanner, i: i})
	}
	return out, refs
}

func (v *Scanners) rows() []line { l, r := v.layout(); v.refs = r; return l }

func (v *Scanners) refAt(i int) scanRef {
	v.rows()
	if i < 0 || i >= len(v.refs) {
		return scanRef{}
	}
	return v.refs[i]
}

// project is the project under the selection, or the only project when the
// selection is on a scanner.
func (v *Scanners) project() (api.ScanRoot, bool) {
	r := v.refAt(v.sel)
	if r.kind == scanProject || r.kind == scanEngine {
		return v.data.Roots.Items[r.i], true
	}
	if len(v.data.Roots.Items) == 1 {
		return v.data.Roots.Items[0], true
	}
	return api.ScanRoot{}, false
}

func sevRank(s string) int {
	for i, x := range severities {
		if x == strings.ToLower(s) {
			return i
		}
	}
	return len(severities)
}

// topSeverity is the most severe severity with a non-zero count.
func topSeverity(m map[string]int) string {
	best := ""
	for k, n := range m {
		if n > 0 && (best == "" || sevRank(k) < sevRank(best)) {
			best = k
		}
	}
	return best
}

// Render implements app.View.
func (v *Scanners) Render(env app.Env, w, h int) []string {
	v.sec.name = "Security Scanners"
	rows := v.rows()
	st := v.sec.lines("r")
	if v.sec.loaded && len(st) == 0 {
		if len(v.data.Roots.Items) == 0 {
			st = append(st, EmptyScanners)
		}
		if !v.data.Roots.Available {
			st = append(st, "bellu-scan is not available in this Core.")
		}
	}
	v.clampSel(len(rows))
	if len(rows) > 0 && rows[v.sel].Head {
		v.sel = selectable(rows, v.sel, 1)
	}
	return v.renderPage(env, w, h, rows, st, "↑↓ select  enter engines  space check  s scan  S rescan  c cancel  a auto-scan  n add root  d remove root  r reload  esc back")
}

// Action implements app.View.
func (v *Scanners) Action(_ app.Env, a keys.Action) (app.Outcome, bool) {
	if d, ok := moveAction(a); ok {
		v.step(v.rows(), d)
		return app.Outcome{}, true
	}
	if a == keys.ActSubmit {
		return v.activate(), true
	}
	return app.Outcome{}, false
}

// activate opens or closes the engine picker of the project under the
// selection, or checks or unchecks the engine under it.
func (v *Scanners) activate() app.Outcome {
	switch r := v.refAt(v.sel); r.kind {
	case scanProject:
		p := v.data.Roots.Items[r.i].Path
		v.open[p] = !v.open[p]
	case scanEngine:
		v.toggleEngine(v.data.Roots.Items[r.i].Path, r.engine)
	}
	return app.Outcome{}
}

// failNote is the failure message of a scanners request: it names the page and
// the request, keeps the data shown and offers retry (Requirement 21.136).
func (v *Scanners) failNote(what, msg, request string) {
	text := "Security Scanners: " + what + " failed"
	if request != "" {
		text += " (" + request + ")"
	}
	text += ": " + msg + " Press r to retry."
	v.setNote(text, true)
}

// Key implements app.View.
func (v *Scanners) Key(env app.Env, k dialogs.Key) app.Outcome {
	v.setup()
	if isEsc(k) {
		return app.Outcome{Msgs: []any{home()}}
	}
	t, ok := printable(k)
	if !ok {
		return app.Outcome{}
	}
	switch t {
	case "S":
		return v.scan(true)
	case " ":
		return v.activate()
	}
	switch strings.ToLower(t) {
	case copyKey:
		if out, ok := copyDiagnostics(env, &v.sec); ok {
			return out
		}
	case "r":
		v.setNote("", false)
		if v.sec.retry() {
			return reload(app.PageScanners, "")
		}
	case "s":
		return v.scan(false)
	case "c":
		return v.cancel()
	case "a":
		return v.autoScan()
	case "n":
		return app.Outcome{Msgs: []any{openDialog(DialogPrompt, "title", "Add scan root: project directory", "placeholder", "/absolute/path",
			"page", app.PageScanners, "section", "", "op", app.OpRootAdd, "input", "path")}}
	case "d":
		return v.removeRoot()
	case "j":
		v.step(v.rows(), 1)
	case "k":
		v.step(v.rows(), -1)
	}
	return app.Outcome{}
}

// scan starts a scan of the project under the selection with bellu-scan. On a
// scanner row it queues a job of that scanner's kind for the project.
func (v *Scanners) scan(force bool) app.Outcome {
	r := v.refAt(v.sel)
	p, ok := v.project()
	if !ok {
		v.setNote("Select a project first.", false)
		return app.Outcome{}
	}
	if !v.data.Roots.Available && r.kind != scanScanner {
		v.setNote("bellu-scan is not available in this Core.", true)
		return app.Outcome{}
	}
	v.setNote("", false)
	if r.kind == scanScanner {
		s := v.data.Scanners.Items[r.i]
		return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageScanners, "", app.OpScanJob, "kind", s.Kind, "target", p.Path)}}
	}
	kv := []string{"path", p.Path, "force", strconv.FormatBool(force)}
	avail := availableEngines(v.data.Scanners, v.data.Roots.Available)
	if _, changed := v.choice[p.Path]; changed {
		sel := v.selected(p.Path, avail)
		if len(sel) == 0 {
			v.setNote("Check at least one engine to scan.", true)
			return app.Outcome{}
		}
		kv = append(kv, "engines", strings.Join(sel, ","))
	}
	return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageScanners, "", app.OpScanProject, kv...)}}
}

// cancel cancels the scan the selection stands for.
func (v *Scanners) cancel() app.Outcome {
	var id string
	switch r := v.refAt(v.sel); r.kind {
	case scanScanner:
		s := v.data.Scanners.Items[r.i]
		id = v.jobs[s.Kind]
		if id == "" && s.LastRun != nil && (s.LastRun.Status == "queued" || s.LastRun.Status == "running") {
			id = s.LastRun.ID
		}
	case scanProject, scanEngine:
		id = v.active[v.data.Roots.Items[r.i].Path]
	}
	if id == "" {
		v.setNote("There is no scan to cancel here.", false)
		return app.Outcome{}
	}
	v.setNote("", false)
	return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageScanners, "", app.OpScanCancel, "id", id)}}
}

// autoScan toggles the automatic scan of the project under the selection.
func (v *Scanners) autoScan() app.Outcome {
	r := v.refAt(v.sel)
	if r.kind != scanProject && r.kind != scanEngine {
		v.setNote("Select a project first.", false)
		return app.Outcome{}
	}
	p := v.data.Roots.Items[r.i]
	return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageScanners, "", app.OpAutoScan,
		"path", p.Path, "on", strconv.FormatBool(!p.AutoScan))}}
}

func (v *Scanners) removeRoot() app.Outcome {
	r := v.refAt(v.sel)
	if r.kind != scanProject {
		v.setNote("Select a project first.", false)
		return app.Outcome{}
	}
	p := v.data.Roots.Items[r.i]
	return app.Outcome{Msgs: []any{openDialog(DialogConfirm, "title", "Remove scan root", "message", "Stop watching "+p.Path+"? Its findings stay.",
		"page", app.PageScanners, "section", "", "op", app.OpRootDel, "a.path", p.Path)}}
}

// readLogs reads the event log of the last scan of each project that has one
// and whose log was not read yet, at most 10 at a time.
func (v *Scanners) readLogs() []store.Effect {
	var effs []store.Effect
	for _, r := range v.data.Roots.Items {
		if len(effs) == 10 {
			break
		}
		if r.ScanID == "" || v.logAsked[r.Path] || v.prog[r.Path] != nil {
			continue
		}
		v.logAsked[r.Path] = true
		// A scan that runs now (started elsewhere) is followed live; the log
		// of a finished one is read once.
		running := r.Status == "running" || r.Status == "queued"
		p := &scanProgress{ID: r.ScanID, Percent: -1, LogOnly: !running, Engines: map[string]string{}}
		v.prog[r.Path] = p
		if running {
			v.active[r.Path] = r.ScanID
		}
		effs = append(effs, follow(p))
	}
	return effs
}

// logLine is one line of the scan log, as the Web_App log shows an event:
// `engine_start sbom`, `file sbom go.mod`, `engine_end sbom ran`.
func logLine(e api.ScanEvent) string {
	parts := []string{e.Kind}
	for _, s := range []string{e.Engine, e.File, e.Status, e.Reason, e.Message} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// follow asks for the next read of the event stream of a scan.
func follow(p *scanProgress) store.Effect {
	return store.NewEffect(app.EffScanFollow, "id", p.ID, "after", strconv.FormatUint(p.After, 10))
}

// lastEvent is the short text of a scan event for the project row.
func lastEvent(e api.ScanEvent) string {
	switch {
	case e.Message != "":
		return e.Message
	case e.Engine != "":
		return strings.TrimSpace(e.Engine + " " + e.Status)
	}
	return e.Kind
}

// Message implements app.MessageView.
func (v *Scanners) Message(env app.Env, msg any) app.Outcome {
	v.setup()
	switch m := msg.(type) {
	case app.PageLoaded:
		if d, ok := m.Data.(app.ScannersData); ok && m.Page == app.PageScanners {
			v.data = d
			v.sec.done()
			v.sec.name = "Security Scanners"
			return app.Outcome{Effects: v.readLogs()}
		}
	case app.PageFailed:
		if m.Page == app.PageScanners {
			v.sec.fail(m)
		}
	case app.PageActionResult:
		if m.Page == app.PageScanners {
			return v.actionResult(env, m)
		}
	case app.ScanFollowed:
		return v.followed(env, m)
	}
	return app.Outcome{}
}

func (v *Scanners) actionResult(env app.Env, m app.PageActionResult) app.Outcome {
	what := map[string]string{app.OpScanProject: "Scan", app.OpScanJob: "Scan", app.OpScanCancel: "Cancel", app.OpAutoScan: "Auto-scan",
		app.OpRootAdd: "Add scan root", app.OpRootDel: "Remove scan root"}[m.Op]
	if m.Err != "" {
		v.failNote(what, m.Err, m.Request)
		text := m.Err
		if m.Request != "" {
			text += " (" + m.Request + ")"
		}
		return app.Outcome{Msgs: []any{toast(env, store.ToastError, text)}}
	}
	switch d := m.Data.(type) {
	case api.ProjectScan:
		if d.Skipped {
			v.setNote("Nothing changed since the last scan. Press S to scan anyway.", false)
			break
		}
		p := &scanProgress{ID: d.ScanID, Percent: -1, Engines: map[string]string{}}
		v.prog[d.Directory], v.active[d.Directory] = p, d.ScanID
		v.logs[d.Directory], v.logAsked[d.Directory] = nil, true
		v.setNote("Scan started: "+d.Directory, false)
		return app.Outcome{Effects: []store.Effect{follow(p), app.PageLoad(app.PageScanners, "")}}
	case api.ScanJob:
		if m.Op == app.OpScanCancel {
			v.setNote("Scan "+d.Status+".", false)
			for path, id := range v.active {
				if id == d.ID {
					delete(v.active, path)
					delete(v.prog, path)
				}
			}
			break
		}
		for _, s := range v.data.Scanners.Items {
			if s.Kind == d.Kind {
				v.jobs[s.Kind] = d.ID
			}
		}
		v.setNote("Scan "+d.Status+" ("+d.ID+")", false)
		return reload(app.PageScanners, "")
	case api.ScanRoot:
		for i := range v.data.Roots.Items {
			if v.data.Roots.Items[i].Path == d.Path {
				v.data.Roots.Items[i].AutoScan = d.AutoScan // the value the Core returns
			}
		}
		v.setNote("Auto-scan "+map[bool]string{true: "on", false: "off"}[d.AutoScan]+": "+d.Path, false)
	default:
		v.setNote("Done.", false)
	}
	return app.Outcome{}
}

// followed applies one read of a scan's event stream and asks for the next one
// until the scan is done.
func (v *Scanners) followed(_ app.Env, m app.ScanFollowed) app.Outcome {
	var path string
	var p *scanProgress
	for k, x := range v.prog {
		if x.ID == m.ID {
			path, p = k, x
		}
	}
	if p == nil {
		return app.Outcome{}
	}
	if m.Err != "" {
		if !p.LogOnly {
			v.failNote("Scan progress", m.Err, m.Request)
		}
		delete(v.prog, path)
		return app.Outcome{}
	}
	pr := m.Progress
	if p.Engines == nil {
		p.Engines = map[string]string{}
	}
	for _, e := range pr.Events {
		v.logs[path] = append(v.logs[path], logLine(e))
		switch e.Kind {
		case "engine_start":
			p.Engines[e.Engine] = "running"
		case "engine_end":
			p.Engines[e.Engine] = e.Status
		}
	}
	if n := len(v.logs[path]); n > maxLogLines {
		v.logs[path] = v.logs[path][n-maxLogLines:]
	}
	if p.LogOnly {
		p.After, p.Rounds = pr.LastSeq, p.Rounds+1
		if pr.Done || len(pr.Events) == 0 || p.Rounds >= 20 {
			delete(v.prog, path)
			return app.Outcome{}
		}
		return app.Outcome{Effects: []store.Effect{follow(p)}}
	}
	if pr.Percent >= 0 {
		p.Percent = pr.Percent
	}
	if n := len(pr.Events); n > 0 {
		p.Last = lastEvent(pr.Events[n-1])
	}
	p.After, p.Rounds = pr.LastSeq, p.Rounds+1
	if pr.Done {
		p.Done, p.Status = true, pr.Status
		delete(v.active, path)
		v.setNote("Scan "+pr.Status+": "+path, pr.Status == "failed")
		return reload(app.PageScanners, "")
	}
	if p.Rounds >= maxFollowRounds {
		return app.Outcome{}
	}
	return app.Outcome{Effects: []store.Effect{follow(p)}}
}
