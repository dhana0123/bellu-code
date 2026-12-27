package home_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
)

// Feature: tui-reference-consistency, Property: slash aliases never shadow Core commands
// **Validates: Requirements 5.3**
func TestPropHomeAliasNeverShadowsCoreCommand(t *testing.T) {
	aliases := keys.SlashAliases()
	termtest.Check(t, func(rt *rapid.T) {
		a := rapid.SampledFrom(aliases).Draw(rt, "alias")
		asCore := rapid.Bool().Draw(rt, "asCore")
		others := rapid.SliceOfNDistinct(rapid.StringMatching(`z[a-z]{1,6}`), 0, 5, func(s string) string { return s }).Draw(rt, "others")
		var items []composer.Item
		for _, n := range others {
			items = append(items, composer.Item{Name: n, Kind: "command"})
		}
		if asCore {
			items = append(items, composer.Item{Name: a.Name, Kind: "command"})
		}
		f := &fakeAPI{}
		h := noTimerRig(f)
		h.Send(composerui.SlashLoaded{Owner: composerui.OwnerHome, Items: items})
		for _, c := range "/" + a.Name {
			h.Send(tea.KeyPressMsg{Code: c, Text: string(c)})
		}
		h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
		h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
		if asCore {
			if !slices.Equal(f.prompts, []string{"/" + a.Name}) {
				rt.Fatalf("Core command %q not sent: prompts %v", a.Name, f.prompts)
			}
		} else if len(f.prompts) != 0 || f.created != 0 {
			rt.Fatalf("alias %q sent to the Core: prompts %v created %d", a.Name, f.prompts, f.created)
		}
	})
}

// noTimerRig is the home rig with timers that fail at once, so toasts raised
// by an alias action do not wait in real time.
func noTimerRig(f *fakeAPI) *app.Headless {
	scope := home.Scope{ProjectID: "p1"}
	ctrl := home.NewController(f, scope, func() time.Time { return t0 })
	runner := &app.Runner{API: f, Now: func() time.Time { return t0 },
		Sleep: func(context.Context, time.Duration) error { return errors.New("no timers in tests") }}
	ctrl.Register(runner)
	reg := app.NewRegistry()
	home.Register(reg, home.New(ctrl, home.Options{Version: "1.2.3", Path: projectPath, Scope: scope}))
	return app.NewHeadless(app.Options{Registry: reg, Runner: runner, Now: func() time.Time { return t0 }}, 100, 24)
}
