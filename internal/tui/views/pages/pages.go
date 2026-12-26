// Package pages holds the page destinations of the terminal UI: Projects,
// Customize, Settings and the three Security pages (Requirements 10.8 to
// 10.11 and 11.1, 11.9 to 11.11). Each page is an app.View registered with
// Register; its loads and writes are effects of app/page_effects.go.
package pages

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
)

// Dialog kinds the pages register.
const (
	DialogPrompt  store.DialogKind = "pages.prompt"
	DialogConfirm store.DialogKind = "pages.confirm"
)

// Options configure the pages.
type Options struct {
	// NoColor renders without color.
	NoColor bool
}

// Pages are the views of the page destinations.
type Pages struct {
	Projects  *Projects
	Customize *Customize
	Settings  *Settings
	Findings  *Findings
	BOM       *BOM
	Scanners  *Scanners
}

// Register creates the pages and installs them, and the two dialogs they use,
// in reg.
func Register(reg *app.Registry, opts Options) *Pages {
	p := &Pages{
		Projects:  &Projects{base: newBase("Projects", opts)},
		Customize: &Customize{base: newBase("Customize", opts)},
		Settings:  &Settings{base: newBase("Settings", opts)},
		Findings:  &Findings{base: newBase("Security Findings", opts)},
		BOM:       &BOM{base: newBase("Security BOM", opts)},
		Scanners:  &Scanners{base: newBase("Security Scanners", opts)},
	}
	p.Customize.init()
	p.Settings.init()
	reg.Page(app.PageProjects, p.Projects)
	reg.Page(app.PageCustomize, p.Customize)
	reg.Page(app.PageSettings, p.Settings)
	reg.Page(app.PageFindings, p.Findings)
	reg.Page(app.PageBOM, p.BOM)
	reg.Page(app.PageScanners, p.Scanners)
	reg.Dialog(DialogPrompt, promptDialog)
	reg.Dialog(DialogConfirm, confirmDialog)
	registerExtDialogs(reg)
	return p
}

// ---- theme ----

func paint(env app.Env, noColor bool, tok theme.Token, s string) string {
	belluThm := theme.Or(env.State.Theme.Colors)
	if noColor || belluThm == nil || s == "" || tok == "" {
		return s
	}
	mode := theme.Dark
	if env.State.Theme.Mode == "light" {
		mode = theme.Light
	}
	c, err := belluThm.ColorAt(mode, tok, theme.Truecolor)
	if err != nil {
		return s
	}
	return render.FG(c.R, c.G, c.B) + s + "\x1b[0m"
}

// Theme tokens the pages use.
const (
	tokError   theme.Token = "error"
	tokWarning theme.Token = "warning"
	tokInfo    theme.Token = "info"
	tokWeak    theme.Token = "text-weak"
)

// SeverityToken maps a severity to its Theme_Token: critical and high to
// error, medium to warning, low and informational (and any severity the Core
// reports that is not one of the five) to info (Requirement 10.9).
func SeverityToken(sev string) theme.Token {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical", "high":
		return tokError
	case "medium":
		return tokWarning
	}
	return tokInfo
}

// ---- state of one loaded section ----

// section is the load state of one Core request: its name appears in the
// error message (Requirement 10.11), and the data already shown stays while a
// reload runs or fails.
type section struct {
	name        string
	loaded      bool
	pending     bool
	err         string
	unavailable bool
	// req is the failed request as `METHOD path status` (Requirement 21.137).
	req string
}

func (s *section) done() { *s = section{name: s.name, loaded: true} }

func (s *section) fail(f app.PageFailed) {
	s.pending, s.err, s.unavailable, s.req = false, f.Err, f.Unavailable, f.Request
}

// retry marks the section as loading again and clears its error; the data
// already shown stays.
func (s *section) retry() bool {
	s.pending, s.err, s.unavailable, s.req = true, "", false, ""
	return true
}

// reqLines is the Diagnostics section of a failed page, drawn under the
// failure message like the error panel of the Web_App: the failed request as
// `METHOD path status` in the same words as the Diagnostics_Screen, the error
// message, and the Retry and Copy diagnostics actions with their keys
// (Requirements 21.114, 21.115 and 21.137).
func (s *section) reqLines() []string {
	if s.req == "" {
		return nil
	}
	msg := s.err
	if msg == "" {
		msg = "not available from this Core"
	}
	return []string{DiagnosticsHeading, RequestPrefix + s.req, ErrorPrefix + msg, DiagnosticsHint}
}

// Parts of the Diagnostics section of a failed page.
const (
	// DiagnosticsHeading starts the section.
	DiagnosticsHeading = "Diagnostics"
	// ErrorPrefix starts the line with the error message.
	ErrorPrefix = "Error: "
	// DiagnosticsHint lists the actions of the section: Retry (r) repeats the
	// load and Copy diagnostics (y) copies the request and the error through the
	// clipboard. The Show diagnostics action lists every failed request.
	DiagnosticsHint = "r Retry   y Copy diagnostics"
)

// copyKey is the key of Copy diagnostics on a page. `c` is taken on the
// Findings and Scanners pages.
const copyKey = "y"

// failed returns the first section of secs that failed with a request line.
func failed(secs ...*section) *section {
	for _, s := range secs {
		if s != nil && s.req != "" && (s.err != "" || s.unavailable) {
			return s
		}
	}
	return nil
}

// copyDiagnostics copies the diagnostics of the first failed section of secs
// through the clipboard path of the Diagnostics_Screen (screens.EffCopy). ok is
// false when no section failed, and the key is then not handled.
func copyDiagnostics(env app.Env, secs ...*section) (app.Outcome, bool) {
	s := failed(secs...)
	if s == nil {
		return app.Outcome{}, false
	}
	f := screens.Failure{Method: "GET", Path: "(" + s.name + ")", Message: s.err, CoreVersion: "", At: env.Now}
	if s.err == "" {
		f.Message = "not available from this Core"
	}
	if m, p, st, ok := screens.ParseRequestLine(s.req); ok {
		f.Method, f.Path, f.Status = m, p, st
	}
	text := screens.DiagnosticsText([]screens.Failure{f})
	return app.Outcome{Effects: []store.Effect{store.NewEffect(screens.EffCopy, "text", text, "label", "Copied diagnostics")}}, true
}

// RequestPrefix starts the line that names a failed request.
const RequestPrefix = "Failed request: "

// lines returns the status lines of the section: the failure with its retry
// action, the "not available" note, or the loading note.
func (s *section) lines(retryKey string) []string {
	switch {
	case s.unavailable:
		return append([]string{s.name + " is not available from this Core. Press " + retryKey + " to retry."}, s.reqLines()...)
	case s.err != "":
		return append([]string{"Could not load " + s.name + ": " + s.err + " Press " + retryKey + " to retry."}, s.reqLines()...)
	case !s.loaded || s.pending:
		return []string{"Loading " + s.name + "..."}
	}
	return nil
}

// ---- common view state ----

// base holds what every page shares: the selection, the note of the last
// write and the rendering options.
type base struct {
	title string
	opts  Options
	sel   int
	note  string // result of the last write, shown under the list
	noteE bool   // the note is an error
}

func newBase(title string, o Options) base { return base{title: title, opts: o} }

func (b *base) setNote(s string, isErr bool) { b.note, b.noteE = s, isErr }

// moveSel moves the selection within n rows, without wrapping.
func (b *base) moveSel(delta, n int) {
	b.sel += delta
	if b.sel >= n {
		b.sel = n - 1
	}
	if b.sel < 0 {
		b.sel = 0
	}
}

// clampSel keeps the selection inside n rows after the list changed.
func (b *base) clampSel(n int) {
	if b.sel >= n {
		b.sel = n - 1
	}
	if b.sel < 0 {
		b.sel = 0
	}
}

// line is one row of a page list. Text is plain; Tok colors the whole row.
type line struct {
	Text string
	Tok  theme.Token
	// Head marks a heading row: it cannot be selected.
	Head bool
}

// frame lays out a page: a title row, the head rows, the list with the
// selection kept visible, the status rows and the hint row.
func (b *base) frame(env app.Env, w, h int, head []string, rows []line, status []string, hint string) []string {
	out := []string{paint(env, b.opts.NoColor, "", render.Truncate(b.title, w))}
	for _, s := range head {
		out = append(out, render.Truncate(s, w))
	}
	var foot []string
	for _, st := range status {
		foot = append(foot, paintFailure(env, b.opts.NoColor, render.Truncate(st, w)))
	}
	if b.note != "" {
		tok := theme.Token("")
		if b.noteE {
			tok = tokError
		}
		foot = append(foot, paint(env, b.opts.NoColor, tok, render.Truncate(b.note, w)))
	}
	foot = append(foot, paint(env, b.opts.NoColor, tokWeak, render.Truncate(hint, w)))
	room := h - len(out) - len(foot)
	if room < 1 {
		room = 1
	}
	top := 0
	if b.sel >= room {
		top = b.sel - room + 1
	}
	for i := top; i < len(rows) && i < top+room; i++ {
		r := rows[i]
		prefix := "  "
		if i == b.sel && !r.Head {
			prefix = "> "
		}
		txt := render.Truncate(prefix+r.Text, w)
		out = append(out, paint(env, b.opts.NoColor, r.Tok, txt))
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

// paintFailure paints the failure lines of a section in the error token.
func paintFailure(env app.Env, noColor bool, s string) string {
	if strings.HasPrefix(s, "Could not load ") || strings.HasPrefix(s, RequestPrefix) || strings.HasPrefix(s, ErrorPrefix) || strings.Contains(s, " is not available from this Core.") {
		return paint(env, noColor, tokError, s)
	}
	return s
}

// selectable returns the index of the next selectable row from i in direction
// d (heading rows are skipped), or i when there is none.
func selectable(rows []line, i, d int) int {
	for j := i + d; j >= 0 && j < len(rows); j += d {
		if !rows[j].Head {
			return j
		}
	}
	return i
}

func (b *base) step(rows []line, d int) {
	b.clampSel(len(rows))
	if len(rows) == 0 {
		return
	}
	if rows[b.sel].Head {
		b.sel = selectable(rows, b.sel, 1)
	}
	b.sel = selectable(rows, b.sel, d)
}

// ---- messages and helpers ----

func toast(env app.Env, level store.ToastLevel, text string) store.ToastShown {
	return store.ToastShown{Level: level, Text: store.ErrorToastText(text), At: env.Now.UnixMilli()}
}

func home() store.Navigate { return store.Navigate{Route: store.Route{Kind: store.RouteHome}} }

func reload(page, sec string, kv ...string) app.Outcome {
	return app.Outcome{Effects: []store.Effect{app.PageLoad(page, sec, kv...)}}
}

// printable reports whether k is a plain typed key and returns it.
func printable(k dialogs.Key) (string, bool) {
	if k.Chord.Ctrl || k.Chord.Alt || k.Text == "" {
		return "", false
	}
	return k.Text, true
}

func isEsc(k dialogs.Key) bool { return k.Is("esc") }

// moveAction handles the list navigation actions. It reports whether a was one.
func moveAction(a keys.Action) (delta int, ok bool) {
	switch a {
	case keys.ActHistoryPrev:
		return -1, true
	case keys.ActHistoryNext:
		return 1, true
	}
	return 0, false
}

// ---- dialogs ----

func openDialog(kind store.DialogKind, kv ...string) store.DialogOpened {
	args := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		args[kv[i]] = kv[i+1]
	}
	return store.DialogOpened{Dialog: store.DialogState{Kind: kind, Args: args}}
}

// effectOf builds the page action named by the dialog args: page, section and
// op, and every "a.<name>" arg as <name>; input, when set, names the arg that
// receives value.
func effectOf(args map[string]string, value string) store.Effect {
	kv := []string{}
	for k, v := range args {
		if strings.HasPrefix(k, "a.") {
			kv = append(kv, k[2:], v)
		}
	}
	if in := args["input"]; in != "" {
		kv = append(kv, in, value)
	}
	return app.PageAction(args["page"], args["section"], args["op"], kv...)
}

// promptDialog asks for one line of text. When then_title is set a second
// prompt follows, for the arg then_input, before the action runs.
func promptDialog(_ app.Env, d store.DialogState) *app.DialogEntry {
	args := d.Args
	p := dialogs.NewPrompt(args["title"], args["initial"])
	p.Placeholder = args["placeholder"]
	if args["required"] != "false" {
		p.Validate = func(s string) error {
			if strings.TrimSpace(s) == "" {
				return errBlank
			}
			return nil
		}
	}
	return &app.DialogEntry{Dialog: p, Done: func(_ app.Env, r dialogs.Result) app.Outcome {
		v, _ := r.Value.(string)
		if !r.Accepted {
			return app.Outcome{}
		}
		v = strings.TrimSpace(v)
		if args["then_title"] != "" {
			next := map[string]string{}
			for k, x := range args {
				next[k] = x
			}
			next["a."+args["input"]] = v
			next["title"], next["input"], next["placeholder"] = args["then_title"], args["then_input"], args["then_placeholder"]
			next["required"] = args["then_required"]
			delete(next, "then_title")
			delete(next, "then_input")
			delete(next, "then_placeholder")
			delete(next, "then_required")
			return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: DialogPrompt, Args: next}}}}
		}
		return app.Outcome{Effects: []store.Effect{effectOf(args, v)}}
	}}
}

type blankError struct{}

func (blankError) Error() string { return "Enter a value." }

var errBlank error = blankError{}

// confirmDialog asks yes or no, with No selected, before a destructive action.
func confirmDialog(_ app.Env, d store.DialogState) *app.DialogEntry {
	args := d.Args
	return &app.DialogEntry{Dialog: dialogs.NewConfirm(args["title"], args["message"]), Done: func(_ app.Env, r dialogs.Result) app.Outcome {
		if !r.Accepted {
			return app.Outcome{}
		}
		return app.Outcome{Effects: []store.Effect{effectOf(args, "")}}
	}}
}
