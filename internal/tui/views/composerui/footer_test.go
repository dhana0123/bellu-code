package composerui

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func footerState() store.State {
	st := store.State{ActiveAgent: "build"}
	st.Models.Models = []wire.ModelEntry{{ProviderID: "pr", ModelID: "m1", Name: "Model One", ContextLimit: 1000, Efforts: []string{"low", "high"}}}
	st.Selection = store.ModelSelection{Model: wire.ModelRef{ProviderID: "pr", ModelID: "m1"}}
	st.Sessions = map[string]*store.SessionState{"s1": {Meta: wire.SessionInfo{ID: "s1", TokensInput: 420}}}
	return st
}

func TestFooterShowsAgentModelVariantAndContext(t *testing.T) {
	st := footerState()
	if got := Footer(st, "s1", 80, nil); got != "build · Model One · 42%" {
		t.Fatalf("default variant: %q", got)
	}
	st.Selection.Effort = "high"
	if got := Footer(st, "s1", 80, nil); got != "build · Model One · high · 42%" {
		t.Fatalf("with variant: %q", got)
	}
	st.Selection.Effort = "default"
	if got := Footer(st, "s1", 80, nil); strings.Contains(got, "default") {
		t.Fatalf("default is not a label: %q", got)
	}
}

func TestFooterOnHomeOmitsContext(t *testing.T) {
	st := footerState()
	st.Selection.Effort = "low"
	got := Footer(st, "", 80, nil)
	if got != "build · Model One · low" || strings.Contains(got, "%") {
		t.Fatalf("home footer %q", got)
	}
}

func TestFooterDropsContextThenVariantWhenNarrow(t *testing.T) {
	st := footerState()
	st.Selection.Effort = "high"
	full := "build · Model One · high · 42%"
	if got := Footer(st, "s1", render.Width(full)-1, nil); got != "build · Model One · high" {
		t.Fatalf("no context: %q", got)
	}
	if got := Footer(st, "s1", render.Width("build · Model One"), nil); got != "build · Model One" {
		t.Fatalf("no variant: %q", got)
	}
	got := Footer(st, "s1", 10, nil)
	if render.Width(got) > 10 || !strings.HasPrefix(got, "build") {
		t.Fatalf("cut: %q", got)
	}
}

func TestFooterColorsFollowTheTokens(t *testing.T) {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	prof := theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
	line := Footer(footerState(), "s1", 80, NewPainter(prof))
	primary, _ := th.Color(theme.Dark, "primary")
	weak, _ := th.Color(theme.Dark, "text-weak")
	fg := func(c theme.RGB) string { return render.FG(c.R, c.G, c.B) }
	if !strings.Contains(line, fg(primary)+"build"+render.Reset) {
		t.Fatalf("agent is not primary: %q", line)
	}
	if !strings.HasSuffix(line, fg(weak)+"42%"+render.Reset) {
		t.Fatalf("context is not text-weak: %q", line)
	}
	if primary != (theme.RGB{R: 0xFF, G: 0x4A, B: 0x23}) {
		t.Fatalf("primary is %v", primary)
	}
	// NO_COLOR: no color parameter, the agent is bold.
	nc := Footer(footerState(), "s1", 80, NewPainter(theme.Profile{Theme: th, NoColor: true}))
	if strings.Contains(nc, "38;") || !strings.Contains(nc, render.Bold+"build") {
		t.Fatalf("no-color footer %q", nc)
	}
}

func TestFooterFollowsStateChangesInTheNextCall(t *testing.T) {
	st := footerState()
	a := Footer(st, "s1", 80, nil)
	st.ActiveAgent = "plan"
	st.Sessions["s1"].Meta.TokensInput = 900
	b := Footer(st, "s1", 80, nil)
	if a == b || b != "plan · Model One · 90%" {
		t.Fatalf("%q then %q", a, b)
	}
}
