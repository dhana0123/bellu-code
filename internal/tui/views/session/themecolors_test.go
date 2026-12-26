package session

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// The session view paints with the theme of the state when it holds one, and
// with the profile built at launch otherwise (THM-007).
func TestSessionProfileFollowsTheStateTheme(t *testing.T) {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	launch := theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
	v := New(Deps{Profile: launch})
	derived, _ := theme.Bellu()
	c, _ := theme.HexRGB("#102030")
	derived.Tokens[theme.Dark]["error"] = c
	derived.Tokens[theme.Light]["error"] = c

	env := app.Env{State: store.State{}}
	if got := v.profile(env).Paint(theme.RoleError, "x"); strings.Contains(got, "38;2;16;32;48m") {
		t.Fatalf("launch profile painted with the state theme: %q", got)
	}
	env.State.Theme.Colors = derived
	if got := v.profile(env).Paint(theme.RoleError, "x"); !strings.Contains(got, "38;2;16;32;48m") {
		t.Fatalf("state theme ignored: %q", got)
	}
	env.State.Theme.Mode = "light"
	if p := v.profile(env); p.Theme != derived || p.Mode != theme.Light {
		t.Fatalf("light mode lost the state theme: %+v", p)
	}
	if themeKey(env) == themeKey(app.Env{State: store.State{}}) {
		t.Fatal("the render cache key must change with the theme")
	}
	env.State.Theme.Colors = nil
	env.State.Theme.Mode = ""
	if got := v.profile(env).Paint(theme.RoleError, "x"); strings.Contains(got, "38;2;16;32;48m") {
		t.Fatalf("clearing the state theme kept the colors: %q", got)
	}
}
