package dialogs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindCodeMode is the dialog kind of the code-mode Dialog (Requirements 22.39 to
// 22.41). Args: code (the `code` string of the tool input), output (the tool
// output, or the error text when failed is "1"), failed ("1" or "0"), status
// (the tool status: pending, running, completed or error) and duration_ms (the
// `time_updated` minus the `time_created` of the part, empty when unknown).
const KindCodeMode store.DialogKind = "codemode"

// CodeModeTitle is the title of the code-mode Dialog.
const CodeModeTitle = "execute"

// CodeModeStatus is the status line of the Dialog: `Receiving code…` while the
// input streams, `Running` while the call runs, and `Completed · <duration>` or
// `Failed · <duration>` after. A negative durationMS leaves the duration out.
func CodeModeStatus(status string, durationMS int64) string {
	dur := ""
	if durationMS >= 0 {
		dur = " · " + formatDuration(durationMS)
	}
	switch status {
	case "pending", "streaming", "":
		return "Receiving code…"
	case "running":
		return "Running"
	case "error", "failed":
		return "Failed" + dur
	}
	return "Completed" + dur
}

func formatDuration(ms int64) string {
	switch {
	case ms < 1000:
		return strconv.FormatInt(ms, 10) + "ms"
	case ms < 60_000:
		return fmt.Sprintf("%.1fs", float64(ms)/1000)
	}
	s := ms / 1000
	return fmt.Sprintf("%dm %ds", s/60, s%60)
}

var codeANSI = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)")

// CodeModeText cleans a block of the Dialog: ANSI sequences and carriage returns
// are removed and tabs become spaces. With indentJSON set, output that is one
// JSON object or array is indented.
func CodeModeText(s string, indentJSON bool) string {
	s = codeANSI.ReplaceAllString(s, "")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "")
	s = strings.ReplaceAll(s, "\t", "    ")
	if t := strings.TrimSpace(s); indentJSON && (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Valid([]byte(t)) {
		var b bytes.Buffer
		if json.Indent(&b, []byte(t), "", "  ") == nil {
			s = b.String()
		}
	}
	return strings.TrimRight(s, "\n")
}

// CodeMode shows the code and the output of one codemode tool call, with a line
// number gutter. The keys scroll it; `c` copies the code and `o` the output.
type CodeMode struct {
	emitter
	sty      style
	code     string
	output   string
	failed   bool
	status   string
	state    string
	copied   bool
	scroll   int // first visible line of the content
	lastRows int
}

// NewCodeMode creates the Dialog from the arguments of KindCodeMode.
func NewCodeMode(st store.State, args map[string]string) *CodeMode {
	d := &CodeMode{sty: styleOf(st), failed: args["failed"] == "1"}
	d.code = CodeModeText(args["code"], false)
	d.output = CodeModeText(args["output"], !d.failed)
	ms := int64(-1)
	if n, err := strconv.ParseInt(args["duration_ms"], 10, 64); err == nil && n >= 0 {
		ms = n
	}
	status := args["status"]
	if d.failed && status != "error" {
		status = "error"
	}
	d.status = CodeModeStatus(status, ms)
	d.state = status
	return d
}

// Status returns the status line.
func (d *CodeMode) Status() string { return d.status }

// Code returns the code block text.
func (d *CodeMode) Code() string { return d.code }

// Output returns the output block text.
func (d *CodeMode) Output() string { return d.output }

// Key implements Dialog.
func (d *CodeMode) Key(k Key) Result {
	d.copied = false
	page := max(d.lastRows-1, 1)
	switch {
	case k.Cancel(), k.Is("enter"), k.Text == "q":
		return Result{Done: true}
	case k.Text == "c":
		d.effect(EffCopyText, "text", d.code)
		d.copied = true
	case k.Text == "o":
		d.effect(EffCopyText, "text", d.output)
		d.copied = true
	case k.Is("up"):
		d.scroll--
	case k.Is("down"):
		d.scroll++
	case k.Is("pgup"):
		d.scroll -= page
	case k.Is("pgdn"):
		d.scroll += page
	case k.Is("home"):
		d.scroll = 0
	case k.Is("end"):
		d.scroll = 1 << 20
	}
	d.scroll = max(d.scroll, 0)
	return Result{}
}

// Mouse implements MouseHandler: the wheel scrolls.
func (d *CodeMode) Mouse(m Mouse) Result {
	n := m.Rows
	if n <= 0 {
		n = 3
	}
	d.scroll = max(d.scroll+m.Wheel*n, 0)
	return Result{}
}

// content returns every line of the Dialog below the status line: the `Code`
// block, a blank line and the `Output` block.
func (d *CodeMode) content(w int) []string {
	var out []string
	block := func(title, text string, failed bool) {
		out = append(out, d.sty.paint(tokWeak, title))
		if text == "" {
			out = append(out, d.sty.paint(tokWeak, "  (empty)"))
			return
		}
		lines := strings.Split(text, "\n")
		width := len(strconv.Itoa(len(lines)))
		for i, l := range lines {
			gutter := d.sty.paint(tokWeak, fmt.Sprintf("%*d │ ", width, i+1))
			if failed {
				l = d.sty.paint(tokError, l)
			}
			out = append(out, fit(gutter+l, w))
		}
	}
	block("Code", d.code, false)
	out = append(out, "")
	block("Output", d.output, d.failed)
	return out
}

// Render implements Dialog.
func (d *CodeMode) Render(w, h int) []string {
	tok := tokSuccess
	switch d.state {
	case "pending", "streaming", "running", "":
		tok = tokWarning
	case "error", "failed":
		tok = tokError
	}
	status := d.sty.paint(tok, d.status)
	if d.copied {
		status += "  " + d.sty.paint(tokSuccess, "✓ copied")
	}
	body := []string{fit(status, w)}
	room := max(h-2-len(body), 1)
	d.lastRows = room
	all := d.content(w)
	d.scroll = min(d.scroll, max(len(all)-room, 0))
	end := min(d.scroll+room, len(all))
	for _, l := range all[d.scroll:end] {
		body = append(body, fit(l, w))
	}
	return frame(CodeModeTitle, body, "↑↓ scroll  c copy code  o copy output  esc close", w, h)
}

func init() {
	Register(KindCodeMode, func(env Env, d store.DialogState) *Entry {
		return &Entry{Dialog: NewCodeMode(env.State, d.Args)}
	})
}
