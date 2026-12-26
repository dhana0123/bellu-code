package app

// Unit tests of the Route_Screens of Requirement 21 (task 22.32) that need the
// root: the Stats screen loads through the panel effect, and its answer is a
// dialog message, so the root must hand it to the routed views as well as to
// the open dialogs (Requirement 21.1). Before the fix the root gave the answer
// to the dialogs only and the Stats screen stayed at "Loading the statistics…".

import (
	"context"
	"errors"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// statsCore is a fake Core for the context and stats endpoints. The other
// panel calls are not used by these tests.
type statsCore struct {
	PanelAPI
	ctxErr, statsErr error
	asked            []string
}

func (s *statsCore) Context(_ context.Context, id string) (api.ContextUsage, error) {
	s.asked = append(s.asked, "context "+id)
	return api.ContextUsage{Model: "m1", Limit: 200000, Used: 1000}, s.ctxErr
}

func (s *statsCore) Stats(_ context.Context, id string) (api.SessionStats, error) {
	s.asked = append(s.asked, "stats "+id)
	return api.SessionStats{UserMessages: 6, AssistantMessages: 7, Input: 12840, Output: 3150, Model: "m1", Provider: "acme"}, s.statsErr
}

// statsProbe stands in for the Stats screen of views/routes (which imports this
// package): it asks for the statistics as that screen does and records the
// answers it gets.
type statsProbe struct {
	recorder
	got []any
}

func (p *statsProbe) Message(_ Env, msg any) Outcome {
	switch v := msg.(type) {
	case RouteChange:
		if v.To.Kind == store.RoutePage && v.To.Page == PageStats && v.From.Kind == store.RouteSession {
			return Outcome{Effects: []store.Effect{store.NewEffect(panels.EffLoad,
				"panel", string(panels.KindContext), "session_id", v.From.SessionID, "req", "route.stats")}}
		}
	case panels.Loaded, panels.Failed:
		p.got = append(p.got, msg)
	}
	return Outcome{}
}

func statsHarness(t *testing.T, core *statsCore) (*Headless, *statsProbe) {
	t.Helper()
	probe := &statsProbe{}
	reg := NewRegistry()
	reg.Route(store.RouteSession, &recorder{})
	reg.Page(PageStats, probe)
	r := &Runner{API: stubAPI21{}}
	RegisterPanelEffects(r, &PanelEffects{API: core})
	h := NewHeadless(Options{Registry: reg, Runner: r, Prefs: prefs.Default()}, 100, 30)
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	return h, probe
}

func TestStatsScreenReceivesTheCoreStatistics(t *testing.T) {
	core := &statsCore{}
	h, probe := statsHarness(t, core)
	h.Send(RunAction{Action: keys.ActRouteStats})
	if r := h.State().Route; r.Kind != store.RoutePage || r.Page != PageStats {
		t.Fatalf("route %+v", r)
	}
	if len(core.asked) != 2 || core.asked[1] != "stats s1" {
		t.Fatalf("Core calls %v", core.asked)
	}
	if len(probe.got) != 1 {
		t.Fatalf("the Stats screen got %d answers, want 1", len(probe.got))
	}
	ld, ok := probe.got[0].(panels.Loaded)
	if !ok || ld.Req != "route.stats" || ld.SessionID != "s1" {
		t.Fatalf("answer %+v", probe.got[0])
	}
	d, _ := ld.Data.(panels.ContextData)
	if d.Stats == nil || d.Stats.Input != 12840 || d.Stats.AssistantMessages != 7 {
		t.Fatalf("statistics %+v", d)
	}
}

func TestStatsScreenReceivesTheCoreFailure(t *testing.T) {
	core := &statsCore{ctxErr: errors.New("context endpoint down")}
	h, probe := statsHarness(t, core)
	h.Send(RunAction{Action: keys.ActRouteStats})
	if len(probe.got) != 1 {
		t.Fatalf("the Stats screen got %d answers, want 1", len(probe.got))
	}
	f, ok := probe.got[0].(panels.Failed)
	if !ok || f.Req != "route.stats" || f.Err == "" {
		t.Fatalf("answer %+v", probe.got[0])
	}
}
