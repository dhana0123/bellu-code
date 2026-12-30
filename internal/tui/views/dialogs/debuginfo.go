package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindDebug is the dialog kind of the `Debug` Dialog (Requirements 22.15 and
// 22.16). Args: tui_version, core_version (empty when GET /api/info failed),
// time, os, arch, terminal, color_depth, size, session, model and request (the
// request line of the failed request held by the Diagnostics_Screen, empty for
// none). An absent or empty value shows `-`.
const KindDebug store.DialogKind = "debug"

// DebugTitle is the title of the Dialog.
const DebugTitle = "Debug"

// DebugRow is one `Label: value` row of the Dialog.
type DebugRow struct{ Label, Value string }

// DebugRows returns the rows of the Dialog in order. Every value passes through
// Redact, so no credential, token or key shows (Requirement 22.16). A failed
// Core version reads `unavailable`. The row `Failed request` appears only when
// there is a request line.
func DebugRows(args map[string]string) []DebugRow {
	val := func(k string) string {
		if v := strings.TrimSpace(Redact(args[k])); v != "" {
			return v
		}
		return "-"
	}
	core := strings.TrimSpace(args["core_version"])
	if core == "" {
		core = "unavailable"
	}
	rows := []DebugRow{
		{"TUI version", val("tui_version")},
		{"Core version", Redact(core)},
		{"Time", val("time")},
		{"OS", val("os") + "/" + val("arch")},
		{"Terminal", val("terminal")},
		{"Color depth", val("color_depth")},
		{"Size", val("size")},
		{"Session", val("session")},
		{"Model", val("model")},
	}
	if strings.TrimSpace(args["request"]) != "" {
		rows = append(rows, DebugRow{"Failed request", val("request")})
	}
	return rows
}

// DebugText is the text the copy key puts on the clipboard: one `Label: value`
// line per row.
func DebugText(rows []DebugRow) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(r.Label + ": " + r.Value + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// Debug lists the debug rows. `c` or ctrl+y copies them.
type Debug struct {
	emitter
	sty  style
	rows []DebugRow
}

// NewDebug creates the Dialog from the arguments of KindDebug.
func NewDebug(st store.State, args map[string]string) *Debug {
	return &Debug{sty: styleOf(st), rows: DebugRows(args)}
}

// Rows returns the rows.
func (d *Debug) Rows() []DebugRow { return d.rows }

// Key implements Dialog.
func (d *Debug) Key(k Key) Result {
	switch {
	case k.Cancel(), k.Is("enter"), k.Text == "q":
		return Result{Done: true}
	case k.Is("c"), k.Is("ctrl+y"), k.Text == "c":
		d.effect(EffCopyText, "text", DebugText(d.rows))
		d.toast(store.ToastSuccess, "Debug info copied")
	}
	return Result{}
}

// Render implements Dialog.
func (d *Debug) Render(w, h int) []string {
	body := make([]string, 0, len(d.rows))
	for _, r := range d.rows {
		body = append(body, fit(d.sty.paint(tokWeak, r.Label+":")+" "+r.Value, w))
	}
	return frame(DebugTitle, body, "c copy  esc close", w, h)
}

func init() {
	Register(KindDebug, func(env Env, d store.DialogState) *Entry {
		return &Entry{Dialog: NewDebug(env.State, d.Args)}
	})
}
