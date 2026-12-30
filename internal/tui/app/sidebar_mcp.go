package app

import (
	"context"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// The data of the MCP section of the sidebar (Requirements 21.159 and 21.160).
// The section reads GET /api/mcp. The servers are loaded when a session opens
// (the Session_View asks on RouteChange) and when a dialog closes (the MCP dialog may have connected a server); the
// cache is shared by every view that draws the section.

// EffSidebarMCP asks the app to read the MCP servers for the sidebar. The
// result is SidebarMCPLoaded.
const EffSidebarMCP store.EffectKind = "sidebar_mcp_load"

// SidebarMCPLoaded is the result of EffSidebarMCP. A failed read keeps the
// servers shown before.
type SidebarMCPLoaded struct {
	Servers []api.MCPStatus
	Err     string
}

var sidebarMCP struct {
	mu      sync.RWMutex
	servers []api.MCPStatus
}

// SidebarMCPServers returns the MCP servers last read for the sidebar, in the
// order the Core returned them.
func SidebarMCPServers() []api.MCPStatus {
	sidebarMCP.mu.RLock()
	defer sidebarMCP.mu.RUnlock()
	return append([]api.MCPStatus(nil), sidebarMCP.servers...)
}

// SetSidebarMCPServers replaces the cached servers (the launcher and tests).
func SetSidebarMCPServers(list []api.MCPStatus) {
	sidebarMCP.mu.Lock()
	defer sidebarMCP.mu.Unlock()
	sidebarMCP.servers = append([]api.MCPStatus(nil), list...)
}

// mcpLister is the part of the Core client the sidebar section uses.
type mcpLister interface {
	MCP(ctx context.Context) ([]api.MCPStatus, error)
}

// RegisterSidebarMCPEffects adds the handler of EffSidebarMCP to r.Custom.
func RegisterSidebarMCPEffects(r *Runner, a mcpLister) {
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	r.Custom[EffSidebarMCP] = func(ctx context.Context, _ store.Effect) []any {
		cctx, cancel := context.WithTimeout(ctx, PanelCallTimeout)
		defer cancel()
		list, err := a.MCP(cctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return []any{SidebarMCPLoaded{Err: err.Error()}}
		}
		return []any{SidebarMCPLoaded{Servers: list}}
	}
}

func init() {
	// The session view asks for the servers when a session opens (RouteChange);
	// they are read again after a dialog closes, as the MCP dialog connects servers.
	store.RegisterReducer("sidebar.mcp", func(s store.State, m store.Msg) (store.State, []store.Effect) {
		switch m.(type) {
		case store.DialogClosed:
			if s.Route.Kind == store.RouteSession {
				return s, []store.Effect{store.NewEffect(EffSidebarMCP)}
			}
		}
		return s, nil
	})
	RegisterMsgHandler("sidebar_mcp", 50, func(_ *Model, _ Env, msg any) (Outcome, bool) {
		v, ok := msg.(SidebarMCPLoaded)
		if !ok {
			return Outcome{}, false
		}
		if v.Err == "" {
			SetSidebarMCPServers(v.Servers)
		}
		return Outcome{}, true
	})
}
