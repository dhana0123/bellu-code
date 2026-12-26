package routes

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Gallery is the Route_Screen of the Component gallery action: one sample of
// each shared component, drawn with Bellu_Theme tokens (Requirement 21.5). The
// action exists in the Command_Palette only while tui.gallery is true.
type Gallery struct {
	from store.Route
	top  int // first visible row
	rows int // rows of the last render
	view int // visible rows of the last render
}

func init() {
	Register(app.PageGallery, func() app.View { return &Gallery{} })
}

// sampleToasts are the four toast variants with the marks of the toast overlay.
var sampleToasts = []struct {
	mark, text, token string
}{
	{"i ", "Info: the session finished", "info"},
	{"+ ", "Success: the file was saved", "success"},
	{"! ", "Warning: the provider is slow", "warning"},
	{"x ", "Error: the request failed", "error"},
}

// sampleSeverities are the five severities with the tokens the findings use.
var sampleSeverities = []struct{ name, token string }{
	{"critical", "error"}, {"high", "error"}, {"medium", "warning"}, {"low", "info"}, {"informational", "info"},
}

func (g *Gallery) sections(w int) [][]string {
	st := store.NewState()
	st.SessionList = []store.SessionSummary{{ID: "s1", Title: "Fix the build"}, {ID: "s2", Title: "Review"},
		{ID: "s3", Title: "Docs"}, {ID: "s4", Title: "Deploy"}}
	st.TabNav = st.TabNav.Mark("s3", store.UnreadActivity).Mark("s4", store.UnreadError)
	strip := app.TabStrip(app.Tabs{Items: []string{"s1", "s2", "s3", "s4"}, Active: 1}, st, max(w-2, 1))

	var toasts []string
	for _, t := range sampleToasts {
		toasts = append(toasts, app.Paint(theme.Token(t.token), t.mark+t.text))
	}
	var sev []string
	for _, s := range sampleSeverities {
		sev = append(sev, app.Paint(theme.Token(s.token), s.name))
	}
	hunk := []string{
		app.Paint("info", "@@ -1,3 +1,4 @@"),
		app.Paint("text-weak", " func main() {"),
		app.Paint("diffDelete", `-	println("old")`),
		app.Paint("diffAdd", `+	println("new")`),
		app.Paint("diffAdd", `+	println("more")`),
		app.Paint("text-weak", " }"),
	}
	which := app.WhichKeyLines([]keys.Completion{
		{Key: "n", Title: "New session"}, {Key: "l", Title: "Sessions"}, {Key: "m", Title: "Models"},
		{Key: "s", Title: "Status"},
	}, min(max(w-2, 12), 44), 8)
	errScreen := []string{
		app.Paint("error", "Something went wrong"),
		app.Paint("text-weak", "The view stopped; its state is kept."),
		app.Paint("primary", "> Press Enter to go Home"),
	}
	return [][]string{
		{"Toasts", strings.Join(toasts, "\n")},
		{"Spinner", app.Paint("primary", render.SpinnerFrames[0]) + " Working"},
		{"Session tabs", strip},
		{"Pending badge", app.Paint("warning", "● 2 pending")},
		{"Severity tokens", strings.Join(sev, "  ")},
		{"Diff hunk", strings.Join(hunk, "\n")},
		{"Which-key panel", strings.Join(which, "\n")},
		{"Error screen", strings.Join(errScreen, "\n")},
	}
}

// Message remembers the screen the gallery was opened from.
func (g *Gallery) Message(_ app.Env, msg any) app.Outcome {
	if rc, ok := msg.(app.RouteChange); ok && rc.To.Kind == store.RoutePage && rc.To.Page == app.PageGallery {
		*g = Gallery{from: rc.From}
	}
	return app.Outcome{}
}

func (g *Gallery) lines(w int) []string {
	lines := []string{app.Paint("primary", "Component gallery"), ""}
	for _, s := range g.sections(w) {
		lines = append(lines, app.Paint("text-weak", s[0]))
		for _, l := range strings.Split(s[1], "\n") {
			lines = append(lines, "  "+l)
		}
		lines = append(lines, "")
	}
	return append(lines, app.Paint("text-weak", "Up and Down: scroll, Esc: back"))
}

// Render draws the samples from the scroll position.
func (g *Gallery) Render(_ app.Env, w, h int) []string {
	all := g.lines(w)
	g.rows, g.view = len(all), h
	g.top = min(max(g.top, 0), max(len(all)-h, 0))
	out := make([]string, 0, h)
	for _, l := range all[g.top:] {
		if len(out) == h {
			break
		}
		out = append(out, render.Truncate(l, max(w, 0)))
	}
	return out
}

func (g *Gallery) scroll(d int) {
	g.top = min(max(g.top+d, 0), max(g.rows-g.view, 0))
}

// Key scrolls and leaves.
func (g *Gallery) Key(_ app.Env, k dialogs.Key) app.Outcome {
	switch {
	case k.Is("esc") || k.Cancel():
		return back(g.from)
	case k.Is("pgup"):
		g.scroll(-max(g.view-1, 1))
	case k.Is("pgdn"):
		g.scroll(max(g.view-1, 1))
	case k.Is("home"):
		g.top = 0
	case k.Is("end"):
		g.scroll(g.rows)
	}
	return app.Outcome{}
}

// Action scrolls for the history actions that the arrow keys run.
func (g *Gallery) Action(_ app.Env, a keys.Action) (app.Outcome, bool) {
	switch a {
	case keys.ActHistoryPrev:
		g.scroll(-1)
	case keys.ActHistoryNext:
		g.scroll(1)
	case keys.ActInterrupt, keys.ActDialogCancel:
		return back(g.from), true
	default:
		return app.Outcome{}, false
	}
	return app.Outcome{}, true
}

// Mouse scrolls with the wheel.
func (g *Gallery) Mouse(_ app.Env, m dialogs.Mouse) app.Outcome {
	g.scroll(m.Wheel * 3)
	return app.Outcome{}
}
