package app

import (
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

func TestTurnSummaryActionCyclesAndSaves(t *testing.T) {
	m := &Model{}
	m.st.Prefs = prefs.Default()
	env := Env{Now: time.Now()}
	for _, want := range []string{"detailed", "off", "basic"} {
		out := cycleTurnSummary(m, env, keys.ActCycleTurnSummary)
		if got := m.st.Prefs.TurnSummary(); got != want {
			t.Fatalf("preference %q, want %q", got, want)
		}
		if len(out.Effects) != 1 || out.Effects[0].Kind != store.EffSavePrefs ||
			out.Effects[0].Args["key"] != prefs.KeyTurnSummary || out.Effects[0].Args["value"] != want {
			t.Fatalf("effects %+v", out.Effects)
		}
	}
	if !ActionHandled(keys.ActCycleTurnSummary) {
		t.Fatal("no root handler")
	}
}

func TestTPSActionToggles(t *testing.T) {
	m := &Model{}
	m.st.Prefs = prefs.Default()
	env := Env{Now: time.Now()}
	for _, want := range []string{"false", "true"} {
		out := toggleTPS(m, env, keys.ActToggleTPS)
		if m.st.Prefs.ShowTPS() != (want == "true") {
			t.Fatalf("preference after toggle: %v", m.st.Prefs.ShowTPS())
		}
		if len(out.Effects) != 1 || out.Effects[0].Args["key"] != prefs.KeyTPS || out.Effects[0].Args["value"] != want {
			t.Fatalf("effects %+v", out.Effects)
		}
	}
	if !ActionHandled(keys.ActToggleTPS) {
		t.Fatal("no root handler")
	}
}
