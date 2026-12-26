package dialogs

import (
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// A server named by a sidebar row is selected as soon as the list loads
// (Requirement 21.160).
func TestMCPListSelectsTheNamedServer(t *testing.T) {
	d := NewMCPListFor(store.State{})
	d.Select("docs")
	d.Update(MCPLoaded{Servers: []MCPServer{{Name: "github", Status: "connected"}, {Name: "docs", Status: "disabled"}, {Name: "x", Status: "failed"}}})
	if r, ok := d.list.cur(); !ok || r.ID != "docs" {
		t.Fatalf("cursor on %+v", r)
	}
	d2 := NewMCPListFor(store.State{})
	d2.Select("missing")
	d2.Update(MCPLoaded{Servers: []MCPServer{{Name: "github", Status: "connected"}}})
	if r, _ := d2.list.cur(); r.ID != "github" {
		t.Fatalf("unknown name moved the cursor to %q", r.ID)
	}
}

// The pending badge of an Open Dialog row is drawn in the warning token.
func TestOpenDialogPendingBadgeUsesTheWarningToken(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	st := store.NewState()
	st.Pending["s1"] = 2
	d := NewOpenDialog(st, time.UnixMilli(10_000_000))
	d.Update(OpenLoaded{Sessions: []wire.SessionInfo{{ID: "s1", Title: "work", TimeUpdated: 9_000_000}}})
	out := strings.Join(d.Render(80, 20), "\n")
	want := d.sty.paint(tokWarning, "[2 pending]")
	if want == "[2 pending]" || !strings.Contains(out, want) {
		t.Fatalf("badge is not painted:\n%q", out)
	}
}
