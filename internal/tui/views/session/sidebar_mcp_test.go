package session

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

func stripColors(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func TestMCPSidebarSectionHeadingAndRows(t *testing.T) {
	t.Cleanup(func() { app.SetSidebarMCPServers(nil) })
	app.SetSidebarMCPServers(nil)
	if got := mcpSidebar(app.Env{}, "s", 30); got != nil {
		t.Fatalf("section without servers: %v", got)
	}
	app.SetSidebarMCPServers([]api.MCPStatus{
		{Name: "github", Status: "connected"},
		{Name: "broken", Status: "failed", Error: "boom"},
		{Name: "linear", Status: "needs_auth", Auth: "required"},
		{Name: "off", Status: "disabled"},
	})
	t.Setenv("NO_COLOR", "")
	lines := mcpSidebar(app.Env{}, "s", 30)
	if len(lines) != 5 || lines[0] != "MCP 1/4" {
		t.Fatalf("lines %q", lines)
	}
	for i, want := range []string{"github", "broken", "linear", "off"} {
		if got := stripColors(lines[i+1]); got != "  ● "+want {
			t.Errorf("row %d = %q", i, got)
		}
	}
	// success, error, warning and text-weak differ.
	dots := map[string]bool{}
	for _, l := range lines[1:] {
		dots[strings.SplitN(l, "●", 2)[0]] = true
	}
	if len(dots) != 4 {
		t.Fatalf("status colors are not distinct: %q", lines)
	}
	if MCPHeading(0, 0) != "MCP 0/0" {
		t.Fatal("heading")
	}
}

func TestMCPSidebarRowIsPartOfTheSidebarAndOpensTheDialogOnClick(t *testing.T) {
	t.Cleanup(func() { app.SetSidebarMCPServers(nil); clearSidebarGeom() })
	app.SetSidebarMCPServers([]api.MCPStatus{{Name: "github", Status: "connected"}, {Name: "docs", Status: "disabled"}})
	st := store.NewState()
	st.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
	v := New(Deps{})
	lines := v.renderSidebar(app.Env{State: st}, "s1", sidebarWidth, 40)
	y := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "MCP 1/2") {
			y = i
		}
	}
	if y < 0 {
		t.Fatalf("no MCP section:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(stripColors(lines[y+2]), "docs") {
		t.Fatalf("row below the heading: %q", lines[y+2])
	}
	out, ok := sidebarMCPClick(3, y+2)
	if !ok || len(out.Msgs) != 1 {
		t.Fatalf("click on the docs row: %v %v", out, ok)
	}
	d, isOpen := out.Msgs[0].(store.DialogOpened)
	if !isOpen || d.Dialog.Kind != dialogs.KindMCP || d.Dialog.Args["select"] != "docs" {
		t.Fatalf("opened %+v", out.Msgs[0])
	}
	for _, c := range [][2]int{{3, y}, {3, y + 3}, {sidebarWidth, y + 1}, {-1, y + 1}} {
		if _, ok := sidebarMCPClick(c[0], c[1]); ok {
			t.Errorf("click %v outside the rows was handled", c)
		}
	}
	clearSidebarGeom()
	if _, ok := sidebarMCPClick(3, y+1); ok {
		t.Fatal("click handled while the sidebar is hidden")
	}
}
