package routes

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// PageDiff is the page id of the Diff_Viewer Route_Screen. It is opened with
// store.Route{Kind: store.RoutePage, Page: PageDiff, SessionID: id}.
const PageDiff = "diff"

// NoSessionForDiff is the toast shown when the diff action runs outside a session.
const NoSessionForDiff = "Open a session first: the diff viewer shows the changes of one session."

func init() {
	Register(PageDiff, func() app.View { return &diffView{v: panels.NewDiffViewer(panels.DiffOptions{})} })
	app.RegisterHandlers(map[keys.Action]app.Handler{keys.ActDiffOpen: openDiff})
}

// openDiff runs the diff action: from a session it opens the Diff_Viewer in
// place of the Session_View area.
func openDiff(_ *app.Model, env app.Env, _ keys.Action) app.Outcome {
	r := env.State.Route
	switch {
	case r.Kind == store.RouteSession:
		return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: PageDiff, SessionID: r.SessionID}}}}
	case r.Kind == store.RoutePage && r.Page == PageDiff:
		return app.Outcome{}
	}
	return app.Outcome{Msgs: []any{store.ToastShown{Level: store.ToastInfo, Text: NoSessionForDiff, At: env.Now.UnixMilli()}}}
}

// diffView adapts panels.DiffViewer to app.View. The viewer cannot import the
// app package, so the adapter converts the environment and the outcomes.
type diffView struct{ v *panels.DiffViewer }

var (
	_ app.View        = (*diffView)(nil)
	_ app.MouseView   = (*diffView)(nil)
	_ app.MessageView = (*diffView)(nil)
)

func denv(env app.Env) dialogs.Env {
	return dialogs.Env{State: env.State, Keys: env.Keys, Now: env.Now}
}

func outcome(o panels.DiffOutcome) app.Outcome { return app.Outcome{Msgs: o.Msgs, Effects: o.Effects} }

func (d *diffView) Render(env app.Env, w, h int) []string { return d.v.Render(denv(env), w, h) }

func (d *diffView) Key(env app.Env, k dialogs.Key) app.Outcome {
	return outcome(d.v.Key(denv(env), k))
}

func (d *diffView) Action(env app.Env, a keys.Action) (app.Outcome, bool) {
	o, ok := d.v.Action(denv(env), a)
	return outcome(o), ok
}

func (d *diffView) Mouse(env app.Env, m dialogs.Mouse) app.Outcome {
	return outcome(d.v.Mouse(denv(env), m))
}

// Message starts a load when the route changes to the viewer and passes the
// answers of the load effect on.
func (d *diffView) Message(env app.Env, msg any) app.Outcome {
	if rc, ok := msg.(app.RouteChange); ok {
		if rc.To.Kind != store.RoutePage || rc.To.Page != PageDiff {
			return app.Outcome{}
		}
		msg = panels.DiffEnter{Session: rc.To.SessionID}
	}
	return outcome(d.v.Message(denv(env), msg))
}

var _ app.FullBodyView = (*diffView)(nil)

// FullBody lets the full screen mode of the viewer take the footer row and the
// strips of the root (Requirement 21.36).
func (d *diffView) FullBody(app.Env) bool { return d.v.FullScreen() }
