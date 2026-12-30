package routes

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// NotFound is the Route_Screen for an identifier the TUI does not provide,
// plugin screens included (Requirement 21.4). The root builds one for each
// identifier it is asked for (app.NotFoundScreen).
type NotFound struct {
	id     string
	actRow int // row of the action at the last render, -1 before it
}

// NewNotFound returns the screen for the identifier id.
func NewNotFound(id string) *NotFound { return &NotFound{id: id, actRow: -1} }

func init() {
	app.NotFoundScreen = func(id string) app.View { return NewNotFound(id) }
}

// BackToHome is the label of the action that opens the Home_View.
const BackToHome = "Back to Home"

func home() app.Outcome {
	return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteHome}}}}
}

// Render shows the message in the error token and the action below it.
func (v *NotFound) Render(_ app.Env, w, h int) []string {
	msg := "Screen not found: " + v.id
	rows := make([]string, h)
	top := max((h-3)/2, 0)
	put := func(y int, s string) {
		if y < h {
			rows[y] = "  " + render.Truncate(s, max(w-2, 0))
		}
	}
	put(top, app.Paint("error", msg))
	v.actRow = top + 2
	put(v.actRow, app.Paint("primary", "> "+BackToHome)+app.Paint("text-weak", "  (Enter)"))
	if v.actRow >= h {
		v.actRow = -1
	}
	return rows
}

// Key opens the Home_View on Enter and Esc.
func (v *NotFound) Key(_ app.Env, k dialogs.Key) app.Outcome {
	if k.Is("enter") || k.Is("esc") || k.Cancel() {
		return home()
	}
	return app.Outcome{}
}

// Action opens the Home_View for the submit action, which Enter runs.
func (v *NotFound) Action(_ app.Env, a keys.Action) (app.Outcome, bool) {
	switch a {
	case keys.ActSubmit, keys.ActInterrupt, keys.ActDialogCancel:
		return home(), true
	}
	return app.Outcome{}, false
}

// Mouse opens the Home_View when the action row is clicked.
func (v *NotFound) Mouse(_ app.Env, m dialogs.Mouse) app.Outcome {
	if m.Wheel == 0 && m.Y == v.actRow {
		return home()
	}
	return app.Outcome{}
}
