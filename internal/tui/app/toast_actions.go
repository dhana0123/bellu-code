package app

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// Toast buttons (Requirement 21.82). A toast may carry actions such as
// `Go to error` and `Go to request`. They are drawn after the text as
// `[label]` in the `primary` token, a click on one runs the action and
// dismisses the toast, and the `toast.action` key runs the first action of the
// newest toast that has one.
func init() {
	RegisterMsgHandler("toast_action", 9, runToastActionMsg)
	RegisterHandlers(map[keys.Action]Handler{keys.ActToastAction: activateToastAction})
}

// RunToastAction asks the root to run action Index of toast ID.
type RunToastAction struct{ ID, Index int }

// GoToTarget is offered to the message views after a toast action opened a
// session. The Session_View goes to Anchor once its rows hold it; when Anchor
// is empty, or does not exist, it finds the row of Action (`Go to error` or
// `Go to request`) itself.
type GoToTarget struct {
	SessionID string
	Anchor    string
	Action    keys.Action
}

// toastGap separates the text of a toast from its buttons and the buttons
// from each other.
const toastGap = "  "

// buttonSpan is the cells [From, To) of a button, from the left edge of the
// toast text.
type buttonSpan struct{ From, To int }

// toastView is how a toast is drawn in a row w cells wide: the plain text of
// the line, its buttons painted, and the span of every button.
type toastView struct {
	plain, painted string
	spans          []buttonSpan
}

// buttonText is the text of a button.
func buttonText(a store.ToastAction) string { return "[" + a.Label + "]" }

// layoutToast lays out ts in w cells. The text gives way to the buttons; when
// even a short text does not fit next to them they are left out, and the keys
// still run the actions.
func layoutToast(ts store.Toast, w int) toastView {
	head := toastMark[ts.Level] + strings.ReplaceAll(ts.Text, "\n", " ")
	var btns []string
	bw := 0
	for _, a := range ts.Actions {
		if a.Label == "" {
			continue
		}
		b := buttonText(a)
		btns = append(btns, b)
		bw += render.Width(toastGap) + render.Width(b)
	}
	if len(btns) == 0 || bw >= w-4 {
		t := render.Truncate(head, w)
		return toastView{plain: t, painted: t}
	}
	t := render.Truncate(head, w-bw)
	v := toastView{plain: t, painted: t}
	col := render.Width(t)
	for _, b := range btns {
		col += render.Width(toastGap)
		v.spans = append(v.spans, buttonSpan{From: col, To: col + render.Width(b)})
		col += render.Width(b)
		v.plain += toastGap + b
		v.painted += toastGap + Paint("primary", b)
	}
	return v
}

// toastButtonAt returns the index of the action of ts drawn at column x of a
// row that starts at left (the first cell of the line), or -1.
func toastButtonAt(ts store.Toast, w, left, x int) int {
	v := layoutToast(ts, w)
	k := 0
	for i, a := range ts.Actions {
		if a.Label == "" {
			continue
		}
		if k < len(v.spans) && x >= left+v.spans[k].From && x < left+v.spans[k].To {
			return i
		}
		k++
	}
	return -1
}

// newestToastAction returns the newest toast with an action.
func newestToastAction(toasts []store.Toast) (store.Toast, bool) {
	for i := len(toasts) - 1; i >= 0; i-- {
		for _, a := range toasts[i].Actions {
			if a.Label != "" {
				return toasts[i], true
			}
		}
	}
	return store.Toast{}, false
}

func activateToastAction(m *Model, _ Env, _ keys.Action) Outcome {
	t, ok := newestToastAction(m.st.Toasts)
	if !ok {
		return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastInfo, Text: "No toast has an action.", At: m.nowMS()}}}
	}
	for i, a := range t.Actions {
		if a.Label != "" {
			return Outcome{Msgs: []any{RunToastAction{ID: t.ID, Index: i}}}
		}
	}
	return Outcome{}
}

// runToastActionMsg dismisses the toast and runs its action. An action with a
// session opens it first, so a jump from another session or from Home lands
// on the row.
func runToastActionMsg(m *Model, _ Env, msg any) (Outcome, bool) {
	r, ok := msg.(RunToastAction)
	if !ok {
		return Outcome{}, false
	}
	var t store.Toast
	found := false
	for _, x := range m.st.Toasts {
		if x.ID == r.ID {
			t, found = x, true
		}
	}
	if !found || r.Index < 0 || r.Index >= len(t.Actions) {
		return Outcome{}, true
	}
	a := t.Actions[r.Index]
	out := Outcome{Msgs: []any{store.ToastExpired{ID: t.ID}}}
	if id := a.Args[store.ToastArgSession]; id != "" {
		route := store.Route{Kind: store.RouteSession, SessionID: id}
		if m.st.Route != route {
			out.Msgs = append(out.Msgs, store.Navigate{Route: route})
		}
		out.Msgs = append(out.Msgs, GoToTarget{SessionID: id, Anchor: a.Args[store.ToastArgAnchor], Action: keys.Action(a.Action)})
		return out, true
	}
	out.Msgs = append(out.Msgs, RunAction{Action: keys.Action(a.Action)})
	return out, true
}
