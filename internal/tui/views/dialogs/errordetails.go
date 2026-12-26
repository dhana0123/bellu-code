package dialogs

import (
	"encoding/json"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindErrorDetails is the dialog kind of the error details dialog.
const KindErrorDetails store.DialogKind = "error_details"

// ErrorText returns the text of the most recent error of a session: the last
// session.error notice, else the error of the newest message that has one.
// It returns "" when the session has none.
func ErrorText(st store.State, sessionID string) string {
	ss := st.Sessions[sessionID]
	if ss == nil {
		return ""
	}
	if n := len(ss.Errors); n > 0 {
		e := ss.Errors[n-1]
		head := strings.Trim(e.ProviderID+"/"+e.ModelID, "/")
		if head != "" {
			return head + "\n\n" + e.Text
		}
		return e.Text
	}
	for i := len(ss.Order) - 1; i >= 0; i-- {
		ms := ss.Messages[ss.Order[i]]
		if ms == nil || len(ms.Meta.Error) == 0 || string(ms.Meta.Error) == "null" {
			continue
		}
		var s string
		if json.Unmarshal(ms.Meta.Error, &s) == nil {
			return s
		}
		var buf strings.Builder
		var v any
		if json.Unmarshal(ms.Meta.Error, &v) == nil {
			if b, err := json.MarshalIndent(v, "", "  "); err == nil {
				buf.Write(b)
				return buf.String()
			}
		}
		return string(ms.Meta.Error)
	}
	return ""
}

// ErrorDetails shows the full text of an error with scrolling. Ctrl+y (or c)
// copies it through EffCopyText.
type ErrorDetails struct {
	emitter
	text string
	top  int
	last int // body rows of the last render
}

// NewErrorDetails creates the dialog for text.
func NewErrorDetails(text string) *ErrorDetails { return &ErrorDetails{text: text, last: 1} }

// Text returns the error text.
func (d *ErrorDetails) Text() string { return d.text }

func (d *ErrorDetails) lines(w int) []string {
	var out []string
	for _, l := range strings.Split(d.text, "\n") {
		out = append(out, render.Wrap(l, w)...)
	}
	return out
}

// Key implements Dialog.
func (d *ErrorDetails) Key(k Key) Result {
	switch {
	case k.Cancel(), k.Is("enter"):
		return Result{Done: true, Accepted: k.Is("enter")}
	case k.Is("ctrl+y"), k.Is("c"):
		d.effect(EffCopyText, "text", d.text)
		d.toast(store.ToastInfo, "Error copied")
	case k.Is("up"), k.Is("k"):
		d.top--
	case k.Is("down"), k.Is("j"):
		d.top++
	case k.Is("pgup"):
		d.top -= d.last
	case k.Is("pgdn"):
		d.top += d.last
	case k.Is("home"):
		d.top = 0
	case k.Is("end"):
		d.top = 1 << 30
	}
	return Result{}
}

// Render implements Dialog.
func (d *ErrorDetails) Render(w, h int) []string {
	all := d.lines(w)
	d.last = h - 2
	if d.last < 1 {
		d.last = 1
	}
	d.top = clamp(d.top, 0, len(all)-d.last)
	end := d.top + d.last
	if end > len(all) {
		end = len(all)
	}
	body := make([]string, 0, d.last)
	for _, l := range all[d.top:end] {
		body = append(body, fit(l, w))
	}
	return frame("Error details", body, "ctrl+y copy  up/down scroll  esc close", w, h)
}
