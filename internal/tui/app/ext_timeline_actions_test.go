package app

import (
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

func TestToggleMarkdownSourceFlipsAndSaves(t *testing.T) {
	m := &Model{}
	m.st.Prefs = prefs.Default()
	env := Env{Now: time.Now()}
	for i, want := range []string{"true", "false"} {
		out := toggleMarkdownSource(m, env, keys.ActToggleMarkdownSource)
		if got := m.st.Prefs.Bool(prefs.KeyMarkdownSource); got != (want == "true") {
			t.Fatalf("toggle %d: preference is %v", i, got)
		}
		if len(out.Effects) != 1 || out.Effects[0].Kind != store.EffSavePrefs ||
			out.Effects[0].Args["key"] != prefs.KeyMarkdownSource || out.Effects[0].Args["value"] != want {
			t.Fatalf("toggle %d: effects %+v", i, out.Effects)
		}
	}
	if !ActionHandled(keys.ActToggleMarkdownSource) {
		t.Fatal("the toggle has no root handler")
	}
}
