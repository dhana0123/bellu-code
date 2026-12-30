package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
)

// TestTUIRunnerRaisesTerminalNotifications checks the runner of `bellu tui`
// has a notifier that writes a bell and one OSC sequence (Requirement 13.10).
func TestTUIRunnerRaisesTerminalNotifications(t *testing.T) {
	var out bytes.Buffer
	env := map[string]string{}
	r := newTUIRunner(tuiLaunch{}, &out, func(k string) string { return env[k] })
	if r.Notify == nil {
		t.Fatal("Runner.Notify is not set")
	}
	r.Run(t.Context(), store.NewEffect(store.EffNotify, "title", "Work", "body", "finished"))
	got := out.String()
	if !strings.HasPrefix(got, "\a") || !strings.Contains(got, "\x1b]9;Work: finished\a") || strings.Count(got, "\x1b]") != 1 {
		t.Fatalf("notification bytes %q", got)
	}
	out.Reset()
	env["VTE_VERSION"] = "7000"
	r = newTUIRunner(tuiLaunch{}, &out, func(k string) string { return env[k] })
	r.Run(t.Context(), store.NewEffect(store.EffNotify, "title", "Work", "body", "needs permission"))
	if !strings.Contains(out.String(), "\x1b]777;notify;Work;needs permission\a") {
		t.Fatalf("OSC 777 not used: %q", out.String())
	}
}

// TestBuildTUIRegistryWiresComposerEffects checks the Composer popups and
// uploads have effect handlers in the command.
func TestBuildTUIRegistryWiresComposerEffects(t *testing.T) {
	client, err := api.New("http://127.0.0.1:1", "u", "")
	if err != nil {
		t.Fatal(err)
	}
	th, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	runner := newTUIRunner(tuiLaunch{Client: client}, &bytes.Buffer{}, func(string) string { return "" })
	buildTUIRegistry(tuiLaunch{Client: client, Files: statefiles.NewMemory(), Theme: th, Prefs: prefs.Default()}, runner)
	for _, k := range []store.EffectKind{composerui.EffSlashLoad, composerui.EffMention, composerui.EffAttach} {
		if runner.Custom[k] == nil {
			t.Errorf("no handler for %s", k)
		}
	}
}
