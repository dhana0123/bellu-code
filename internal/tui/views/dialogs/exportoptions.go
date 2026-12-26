package dialogs

import (
	"strconv"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// Dialog kinds of the export dialogs (Requirements 21.73 to 21.75).
const (
	KindExportOptions store.DialogKind = "export_options" // args: session_id
	KindExportResult  store.DialogKind = "export_result"  // args: path, size, error
)

// EffExport asks the app to read the export of a session and write the file.
// Args: session_id, format, thinking, tools, timestamps ("1" or "0"). The result
// is ExportFinished.
const EffExport store.EffectKind = "dlg21_export"

// ExportFinished is the result of EffExport. The app opens the Export_Result
// Dialog for it.
type ExportFinished struct {
	Path string
	Size int
	Err  string
}

var lastExport = struct {
	mu sync.Mutex
	o  ExportOptions
	ok bool
}{}

// LastExportOptions returns the options of the last export, or the defaults
// before the first one (Requirement 21.73).
func LastExportOptions() ExportOptions {
	lastExport.mu.Lock()
	defer lastExport.mu.Unlock()
	if !lastExport.ok {
		return DefaultExportOptions()
	}
	return lastExport.o
}

// SetLastExportOptions remembers the options of an export.
func SetLastExportOptions(o ExportOptions) {
	lastExport.mu.Lock()
	defer lastExport.mu.Unlock()
	lastExport.o, lastExport.ok = o.Normalize(), true
}

// ExportEffect builds the effect that runs an export.
func ExportEffect(sessionID string, o ExportOptions) store.Effect {
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	return store.NewEffect(EffExport, "session_id", sessionID, "format", o.Normalize().Format,
		"thinking", b(o.Thinking), "tools", b(o.ToolDetail), "timestamps", b(o.Timestamps))
}

// ExportOptionsDialog asks for the format and what to include. Enter exports
// with the chosen options.
type ExportOptionsDialog struct {
	sty     style
	session string
	opts    ExportOptions
	cursor  int
}

const (
	exportRowFormat = iota
	exportRowThinking
	exportRowTools
	exportRowTimestamps
	exportRowExport
	exportRows
)

// NewExportOptions creates the dialog with the options of the last export.
func NewExportOptions(st store.State, sessionID string) *ExportOptionsDialog {
	return &ExportOptionsDialog{sty: styleOf(st), session: sessionID, opts: LastExportOptions()}
}

// Options returns the chosen options.
func (d *ExportOptionsDialog) Options() ExportOptions { return d.opts }

func (d *ExportOptionsDialog) toggle() {
	switch d.cursor {
	case exportRowFormat:
		if d.opts.Format == ExportJSON {
			d.opts.Format = ExportMarkdown
		} else {
			d.opts.Format = ExportJSON
		}
	case exportRowThinking:
		d.opts.Thinking = !d.opts.Thinking
	case exportRowTools:
		d.opts.ToolDetail = !d.opts.ToolDetail
	case exportRowTimestamps:
		d.opts.Timestamps = !d.opts.Timestamps
	}
}

// Key implements Dialog.
func (d *ExportOptionsDialog) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		d.opts = d.opts.Normalize()
		return Result{Done: true, Accepted: true, Value: d.opts}
	case k.Is("up"), k.Is("shift+tab"), k.Text == "k":
		d.cursor = (d.cursor + exportRows - 1) % exportRows
	case k.Is("down"), k.Is("tab"), k.Text == "j":
		d.cursor = (d.cursor + 1) % exportRows
	case k.Is("space"), k.Text == " ", k.Is("left"), k.Is("right"):
		d.toggle()
	}
	return Result{}
}

// Mouse implements MouseHandler: a click on a row selects it and toggles it.
func (d *ExportOptionsDialog) Mouse(m Mouse) Result {
	if m.Wheel != 0 {
		return Result{}
	}
	if i := m.Y - 1; i >= 0 && i < exportRows {
		d.cursor = i
		if i == exportRowExport {
			d.opts = d.opts.Normalize()
			return Result{Done: true, Accepted: true, Value: d.opts}
		}
		d.toggle()
	}
	return Result{}
}

func check(on bool) string {
	if on {
		return "[x]"
	}
	return "[ ]"
}

// Render implements Dialog.
func (d *ExportOptionsDialog) Render(w, h int) []string {
	rows := []string{
		"Format: " + d.opts.Normalize().Format,
		check(d.opts.Thinking) + " Include thinking",
		check(d.opts.ToolDetail) + " Include tool details",
		check(d.opts.Timestamps) + " Include timestamps",
		"Export",
	}
	body := make([]string, len(rows))
	for i, r := range rows {
		line := "  " + r
		if i == exportRowExport {
			line = "  " + d.sty.paint(tokPrimary, "Export")
		}
		if i == d.cursor {
			body[i] = selected(line, w)
		} else {
			body[i] = fit(line, w)
		}
	}
	return frame("Export session", body, "space change  enter export  esc cancel", w, h)
}

// ExportResultDialog shows where the export was written, or why it failed.
type ExportResultDialog struct {
	emitter
	sty    style
	path   string
	size   int
	err    string
	cursor int // 0 Copy path, 1 Close
}

// NewExportResult creates the dialog. A non-empty err shows the failure in the
// error token and offers only Close.
func NewExportResult(st store.State, path string, size int, err string) *ExportResultDialog {
	d := &ExportResultDialog{sty: styleOf(st), path: path, size: size, err: err}
	if err != "" {
		d.cursor = 1
	}
	return d
}

// Key implements Dialog.
func (d *ExportResultDialog) Key(k Key) Result {
	switch {
	case k.Cancel(), k.Text == "q":
		return Result{Done: true}
	case k.Text == "c":
		d.copyPath()
	case k.Is("left"), k.Is("right"), k.Is("tab"), k.Is("shift+tab"), k.Text == "h", k.Text == "l":
		if d.err == "" {
			d.cursor = 1 - d.cursor
		}
	case k.Is("enter"):
		if d.cursor == 0 && d.err == "" {
			d.copyPath()
			return Result{}
		}
		return Result{Done: true, Accepted: true}
	}
	return Result{}
}

func (d *ExportResultDialog) copyPath() {
	if d.err == "" {
		d.effect(EffCopyText, "text", d.path)
	}
}

// Render implements Dialog.
func (d *ExportResultDialog) Render(w, h int) []string {
	var body []string
	if d.err != "" {
		body = append(body, fit(d.sty.errLine("Export failed: "+d.err), w))
	} else {
		body = append(body, fit("File: "+d.path, w), fit("Size: "+strconv.Itoa(d.size)+" bytes", w))
	}
	body = append(body, "")
	btn := func(text string, on bool) string {
		if on {
			return selected(" "+text+" ", len(text)+2)
		}
		return " " + text + " "
	}
	if d.err == "" {
		body = append(body, btn("Copy path", d.cursor == 0)+" "+btn("Close", d.cursor == 1))
	} else {
		body = append(body, btn("Close", true))
	}
	return frame("Export result", body, "c copy path  enter choose  esc close", w, h)
}

func init() {
	Register(KindExportOptions, func(env Env, d store.DialogState) *Entry {
		id := d.Args["session_id"]
		if id == "" {
			id = env.State.Route.SessionID
		}
		if id == "" {
			return nil
		}
		return &Entry{Dialog: NewExportOptions(env.State, id), Done: func(_ Env, r Result) Followup {
			o, ok := r.Value.(ExportOptions)
			if !ok || !r.Accepted {
				return Followup{}
			}
			SetLastExportOptions(o) // kept even when the write fails (Requirement 21.75)
			return Followup{Effects: []store.Effect{ExportEffect(id, o)}}
		}}
	})
	Register(KindExportResult, func(env Env, d store.DialogState) *Entry {
		size, _ := strconv.Atoi(d.Args["size"])
		return &Entry{Dialog: NewExportResult(env.State, d.Args["path"], size, d.Args["error"])}
	})
}
