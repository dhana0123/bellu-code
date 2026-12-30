package main

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// TestBuildTUIRegistryWiresViewsAndDialogs checks that the registry holds the
// home and session routes and the core dialog kinds, and that the runner got
// the effect handlers.
func TestBuildTUIRegistryWiresViewsAndDialogs(t *testing.T) {
	client, err := api.New("http://127.0.0.1:1", "u", "")
	if err != nil {
		t.Fatal(err)
	}
	th, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	runner := &app.Runner{API: client}
	l := tuiLaunch{Client: client, Files: statefiles.NewMemory(), Theme: th, Prefs: prefs.Default()}
	reg := buildTUIRegistry(l, runner)

	if len(runner.Custom) == 0 {
		t.Fatal("no effect handlers were registered")
	}
	h := app.NewHeadless(app.Options{Registry: reg, Runner: &app.Runner{API: client}, Prefs: prefs.Default()}, 100, 30)

	// The placeholder draws only the route name; real views draw more.
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
	if strings.TrimSpace(h.View()) == "Home" {
		t.Error("home route is a placeholder")
	}
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	if strings.Contains(h.View(), "Session s1\n") {
		t.Error("session route is a placeholder")
	}

	kinds := []store.DialogKind{
		app.DialogPalette, app.DialogHelp, app.DialogSessions, app.DialogModels,
		app.DialogAgents, app.DialogThemes, app.DialogStatus, app.DialogMessageActions,
		app.DialogApprovals, app.DialogProvider, app.DialogSearch,
		panels.KindChanges, panels.KindFiles, panels.KindContext, panels.KindTasks,
		panels.KindQueue, panels.KindWorktrees, panels.KindSchedules,
		panels.KindArtifacts, panels.KindTerminal,
	}
	for _, k := range kinds {
		hh := app.NewHeadless(app.Options{Registry: reg, Runner: &app.Runner{API: client}, Prefs: prefs.Default()}, 100, 30)
		hh.Send(store.DialogOpened{Dialog: store.DialogState{Kind: k, Args: map[string]string{"session_id": "s", "message_id": "m"}}})
		for _, toast := range hh.State().Toasts {
			if strings.Contains(toast.Text, "not available yet") {
				t.Errorf("dialog %q is not registered", k)
			}
		}
	}
}

// TestBuildTUIRegistryWiresPages checks that every page destination has a view
// and that the page effects are registered.
func TestBuildTUIRegistryWiresPages(t *testing.T) {
	client, err := api.New("http://127.0.0.1:1", "u", "")
	if err != nil {
		t.Fatal(err)
	}
	th, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	runner := &app.Runner{API: client}
	l := tuiLaunch{Client: client, Files: statefiles.NewMemory(), Theme: th, Prefs: prefs.Default()}
	reg := buildTUIRegistry(l, runner)
	for _, eff := range []store.EffectKind{app.EffPageLoad, app.EffPageAction, panels.EffLoad, panels.EffTermAttach} {
		if runner.Custom[eff] == nil {
			t.Errorf("effect %q is not registered", eff)
		}
	}
	for _, page := range []string{
		app.PageProjects, app.PageCustomize, app.PageSettings,
		app.PageFindings, app.PageBOM, app.PageScanners,
	} {
		h := app.NewHeadless(app.Options{Registry: reg, Runner: &app.Runner{API: client}, Prefs: prefs.Default()}, 100, 30)
		h.Send(store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: page}})
		if strings.Contains(h.View(), "Page "+page) {
			t.Errorf("page %q is a placeholder", page)
		}
	}
}
