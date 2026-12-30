package session

import (
	"strconv"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// The MCP section of the sidebar (Requirements 21.159 and 21.160): one row per
// server of GET /api/mcp with a status dot, and the count of connected servers
// over the count of servers in the heading.

// MCPHeading returns the heading of the section: "MCP connected/total".
func MCPHeading(connected, total int) string {
	return "MCP " + strconv.Itoa(connected) + "/" + strconv.Itoa(total)
}

func init() {
	AddSidebarSection("mcp", 20, mcpSidebar)
}

// sidebarGeom is where the last drawn sidebar put its sections, so a click can
// be matched to a row. The sidebar is always at the left edge of the route body.
var sidebarGeom struct {
	mu    sync.Mutex
	ok    bool
	width int
	base  int            // line of the sidebar where the extra sections start
	start map[string]int // first line of each extra section (its heading), counted from base
	mcp   []string       // server names of the MCP rows, in order
	proj  []int          // for each line of the Projects section, its row index or -1
	total int            // lines of the whole sidebar
	h     int            // lines the sidebar area shows
	off   int            // first line shown (the sidebar scroll)
}

// noteSidebarView records the size of the sidebar content, the area and the scroll.
func noteSidebarView(total, h, off int) {
	sidebarGeom.mu.Lock()
	defer sidebarGeom.mu.Unlock()
	sidebarGeom.total, sidebarGeom.h, sidebarGeom.off = total, h, off
}

// sidebarWheel scrolls a sidebar that is taller than its area when the pointer
// is over it, by rows lines (negative is up). It reports whether it did.
func (v *View) sidebarWheel(x, rows int) bool {
	sidebarGeom.mu.Lock()
	defer sidebarGeom.mu.Unlock()
	g := &sidebarGeom
	if !g.ok || x < 0 || x >= g.width || g.total <= g.h {
		return false
	}
	v.sbScroll = max(0, min(v.sbScroll+rows, g.total-g.h))
	return true
}

// noteSidebar records that the sidebar is drawn w cells wide and that its extra
// sections start at line base.
func noteSidebar(w, base int) {
	sidebarGeom.mu.Lock()
	defer sidebarGeom.mu.Unlock()
	sidebarGeom.ok, sidebarGeom.width, sidebarGeom.base = true, w, base
	sidebarGeom.start = map[string]int{}
	sidebarGeom.mcp, sidebarGeom.proj = nil, nil
}

// noteSidebarSection records the first line of an extra section.
func noteSidebarSection(name string, start int) {
	sidebarGeom.mu.Lock()
	defer sidebarGeom.mu.Unlock()
	if sidebarGeom.start != nil {
		sidebarGeom.start[name] = start
	}
}

// clearSidebarGeom forgets the geometry when the sidebar is not drawn.
func clearSidebarGeom() {
	sidebarGeom.mu.Lock()
	defer sidebarGeom.mu.Unlock()
	sidebarGeom.ok, sidebarGeom.mcp, sidebarGeom.proj = false, nil, nil
}

// mcpSidebar draws the section. It is empty, and so hidden, without servers.
func mcpSidebar(_ app.Env, _ string, _ int) []string {
	servers := app.SidebarMCPServers()
	if len(servers) == 0 {
		sidebarGeom.mu.Lock()
		sidebarGeom.mcp = nil
		sidebarGeom.mu.Unlock()
		return nil
	}
	connected := 0
	lines := make([]string, 0, len(servers)+1)
	names := make([]string, 0, len(servers))
	lines = append(lines, "")
	for _, s := range servers {
		srv := dialogs.MCPServer{Name: s.Name, Status: s.Status, Tools: s.Tools, Error: s.Error, Auth: s.Auth}
		if s.Status == "connected" {
			connected++
		}
		lines = append(lines, "  "+app.Paint(dialogs.MCPStatusToken(srv), "●")+" "+s.Name)
		names = append(names, s.Name)
	}
	lines[0] = MCPHeading(connected, len(servers))
	sidebarGeom.mu.Lock()
	sidebarGeom.mcp = names
	sidebarGeom.mu.Unlock()
	return lines
}

// sidebarMCPClick opens the MCP dialog with the clicked server selected. x and y
// are cells of the route body. It reports false for a click outside the rows.
func sidebarMCPClick(x, y int) (app.Outcome, bool) {
	sidebarGeom.mu.Lock()
	defer sidebarGeom.mu.Unlock()
	if !sidebarGeom.ok || x < 0 || x >= sidebarGeom.width || len(sidebarGeom.mcp) == 0 {
		return app.Outcome{}, false
	}
	head, ok := sidebarGeom.start["mcp"]
	if !ok {
		return app.Outcome{}, false
	}
	i := y + sidebarGeom.off - (sidebarGeom.base + head + 1)
	if i < 0 || i >= len(sidebarGeom.mcp) {
		return app.Outcome{}, false
	}
	st := store.DialogState{Kind: dialogs.KindMCP, Args: map[string]string{"select": sidebarGeom.mcp[i]}}
	return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: st}}}, true
}
