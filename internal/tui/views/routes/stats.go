package routes

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// statsReq tags the load of the Stats screen so that its answer is not taken
// for the answer of the Context panel.
const statsReq = "route.stats"

// Stats is the Route_Screen of the stats action (Requirements 21.1 and 21.2):
// message counts, token counts, cost and model of the session that was shown
// when the action ran, read from GET /api/session/{id}/stats.
type Stats struct {
	from    store.Route
	sid     string
	loading bool
	stats   *api.SessionStats
	err     string
}

func init() {
	Register(app.PageStats, func() app.View { return &Stats{} })
}

// back returns to the screen the stats action ran on, with the Timeline scroll
// position and the Composer text as they were (they live in the store).
func back(from store.Route) app.Outcome {
	if from.Kind == store.RouteSession {
		return app.Outcome{Msgs: []any{store.Navigate{Route: from}}}
	}
	return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteHome}}}}
}

// Message follows the route change that opens the screen and the answer of its
// request.
func (v *Stats) Message(_ app.Env, msg any) app.Outcome {
	switch m := msg.(type) {
	case app.RouteChange:
		if m.To.Kind != store.RoutePage || m.To.Page != app.PageStats {
			return app.Outcome{}
		}
		*v = Stats{from: m.From}
		if m.From.Kind != store.RouteSession {
			v.err = "No session is open."
			return app.Outcome{}
		}
		v.sid, v.loading = m.From.SessionID, true
		return app.Outcome{Effects: []store.Effect{store.NewEffect(panels.EffLoad,
			"panel", string(panels.KindContext), "session_id", v.sid, "req", statsReq)}}
	case panels.Loaded:
		if m.Req != statsReq || m.SessionID != v.sid {
			return app.Outcome{}
		}
		v.loading = false
		d, _ := m.Data.(panels.ContextData)
		switch {
		case d.Stats != nil:
			v.stats, v.err = d.Stats, ""
		case d.StatsErr != "":
			v.err = d.StatsErr
		default:
			v.err = "The Core returned no statistics."
		}
	case panels.Failed:
		if m.Req == statsReq && m.SessionID == v.sid {
			v.loading, v.err = false, m.Err
		}
	}
	return app.Outcome{}
}

// Key returns to the session on the cancel key.
func (v *Stats) Key(_ app.Env, k dialogs.Key) app.Outcome {
	if k.Is("esc") || k.Cancel() {
		return back(v.from)
	}
	return app.Outcome{}
}

// Action leaves the screen for the actions that have no meaning on it.
func (v *Stats) Action(_ app.Env, a keys.Action) (app.Outcome, bool) {
	if a == keys.ActInterrupt || a == keys.ActDialogCancel {
		return back(v.from), true
	}
	return app.Outcome{}, false
}

// Lines returns the label and value rows of s.
func statsRows(s api.SessionStats) [][2]string {
	model := s.Model
	if s.Provider != "" && model != "" {
		model = s.Provider + "/" + model
	}
	if model == "" {
		model = "none"
	}
	n := func(x int64) string { return strconv.FormatInt(x, 10) }
	return [][2]string{
		{"User messages", strconv.Itoa(s.UserMessages)},
		{"Assistant messages", strconv.Itoa(s.AssistantMessages)},
		{"Input tokens", n(s.Input)},
		{"Output tokens", n(s.Output)},
		{"Reasoning tokens", n(s.Reasoning)},
		{"Cache read tokens", n(s.CacheRead)},
		{"Cache write tokens", n(s.CacheWrite)},
		{"Cost", fmt.Sprintf("$%.4f", s.Cost)},
		{"Model", model},
	}
}

// Render draws the screen: the title, one row per figure with its label in
// text-weak and its value in text-strong, and the key that leaves.
func (v *Stats) Render(env app.Env, w, h int) []string {
	rows := []string{app.Paint("primary", "Stats"), ""}
	switch {
	case v.loading:
		rows = append(rows, app.Paint("text-weak", "  Loading the statistics…"))
	case v.err != "":
		rows = append(rows, "  "+app.Paint("error", "Could not load the statistics: "+v.err))
	case v.stats != nil:
		for _, r := range statsRows(*v.stats) {
			rows = append(rows, "  "+app.Paint("text-weak", fmt.Sprintf("%-20s", r[0]))+app.Paint("text-strong", r[1]))
		}
	}
	rows = append(rows, "", app.Paint("text-weak", "Esc: back to the session"))
	out := make([]string, 0, h)
	for _, r := range rows {
		out = append(out, " "+render.Truncate(strings.TrimRight(r, " "), max(w-1, 0)))
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
}
