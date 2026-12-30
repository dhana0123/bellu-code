package session

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
)

// A new app instance starts without the sidebar data the previous one read, so
// a golden frame does not depend on the order of the tests.
func TestRegisterResetsTheSidebarPackageState(t *testing.T) {
	ft.mu.Lock()
	ft.worktrees["p1"] = []api.Worktree{{Directory: "/d", Branch: "stale"}}
	ft.mu.Unlock()
	projSide.mu.Lock()
	projSide.loaded, projSide.projects = true, []api.Project{{ID: "p1"}}
	projSide.expanded["p1"] = true
	projSide.cursor = 3
	projSide.mu.Unlock()
	t.Cleanup(ResetSidebarState)

	Register(app.NewRegistry(), Deps{})

	if got := footerBranch("p1", "/d"); got != "" {
		t.Fatalf("footer branch %q survived Register", got)
	}
	projSide.mu.Lock()
	defer projSide.mu.Unlock()
	if projSide.loaded || len(projSide.projects) != 0 || len(projSide.expanded) != 0 || projSide.cursor != -1 {
		t.Fatalf("Projects section data survived Register: %+v", projSide)
	}
}
