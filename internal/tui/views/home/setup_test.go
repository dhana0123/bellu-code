package home_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
)

// setupRig is a Home_View whose setup status request answers with res.
func setupRig(t *testing.T, res app.SetupLoaded) (*app.Headless, *int) {
	t.Helper()
	f := &fakeAPI{}
	scope := home.Scope{ProjectID: "p1"}
	ctrl := home.NewController(f, scope, func() time.Time { return t0 })
	runner := &app.Runner{API: f, Now: func() time.Time { return t0 }}
	ctrl.Register(runner)
	calls := new(int)
	runner.Custom[app.EffSetupStatus] = func(context.Context, store.Effect) []any {
		*calls++
		return []any{res}
	}
	reg := app.NewRegistry()
	home.Register(reg, home.New(ctrl, home.Options{Version: "1.2.3", Path: projectPath, Scope: scope}))
	reg.Dialog(home.DialogProvider, func(app.Env, store.DialogState) *app.DialogEntry {
		return &app.DialogEntry{Dialog: dialogs.NewAlert("Provider", "connect")}
	})
	return app.NewHeadless(app.Options{Registry: reg, Runner: runner, Now: func() time.Time { return t0 }}, 100, 24), calls
}

func status(provider, intel, project, finished, dismissed bool) api.SetupStatus {
	var s api.SetupStatus
	s.Steps.Provider, s.Steps.Intel, s.Steps.Project = provider, intel, project
	for _, b := range []bool{provider, intel, project} {
		if b {
			s.Done++
		}
	}
	s.Finished, s.Dismissed = finished, dismissed
	return s
}

func TestHomeRequestsSetupStatusAndShowsOnlyTheOnboardingHint(t *testing.T) {
	h, calls := setupRig(t, app.SetupLoaded{Status: status(false, false, true, false, false)})
	if *calls == 0 {
		t.Fatal("the setup status was not requested at start")
	}
	got := text(h, 100, 24)
	mustContain(t, got, "Connect provider /connect")
	for _, no := range []string{"Setup ", "Getting started", "[ ] intel"} {
		if strings.Contains(got, no) {
			t.Fatalf("%q shown:\n%s", no, got)
		}
	}
}

func TestHomeHidesOnboardingWhenFinishedOrDismissed(t *testing.T) {
	for name, st := range map[string]api.SetupStatus{
		"finished":  status(false, true, true, true, false),
		"dismissed": status(false, false, false, false, true),
	} {
		h, _ := setupRig(t, app.SetupLoaded{Status: st})
		if got := text(h, 100, 24); strings.Contains(got, "Connect provider") {
			t.Errorf("%s: the onboarding hint shows:\n%s", name, got)
		}
	}
}

// Feature: bellu-code-tui, Property 80: Setup count equals the finished steps
// **Validates: Requirements 21.147, 21.148**
func TestPropSetupCountEqualsFinishedSteps(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		p, i, j := rapid.Bool().Draw(t, "provider"), rapid.Bool().Draw(t, "intel"), rapid.Bool().Draw(t, "project")
		fin, dis := rapid.Bool().Draw(t, "finished"), rapid.Bool().Draw(t, "dismissed")
		s := status(p, i, j, fin, dis)
		n := 0
		for _, b := range []bool{p, i, j} {
			if b {
				n++
			}
		}
		if home.SetupCount(s) != n {
			t.Fatalf("count %d, finished steps %d", home.SetupCount(s), n)
		}
		if home.SetupHidden(s) != (fin || dis) {
			t.Fatalf("hidden %v for finished=%v dismissed=%v", home.SetupHidden(s), fin, dis)
		}
		if want := "Setup " + string(rune('0'+n)) + " of 3"; !strings.HasPrefix(home.SetupText(s), want) {
			t.Fatalf("%q lacks %q", home.SetupText(s), want)
		}
	})
}
