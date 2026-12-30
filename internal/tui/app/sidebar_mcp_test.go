package app

import (
	"context"
	"errors"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

type mcpFake struct {
	list []api.MCPStatus
	err  error
}

func (m mcpFake) MCP(context.Context) ([]api.MCPStatus, error) { return m.list, m.err }

func TestSidebarMCPResultIsCached(t *testing.T) {
	t.Cleanup(func() { SetSidebarMCPServers(nil) })
	SetSidebarMCPServers(nil)
	s := newShell(t, Options{})
	RegisterSidebarMCPEffects(s.runner, mcpFake{list: []api.MCPStatus{{Name: "github", Status: "connected"}}})
	msgs := s.runner.Custom[EffSidebarMCP](context.Background(), store.NewEffect(EffSidebarMCP))
	s.SendAll(msgs...)
	got := SidebarMCPServers()
	if len(got) != 1 || got[0].Name != "github" {
		t.Fatalf("cache %+v", got)
	}
}

func TestSidebarMCPFailureKeepsTheCachedServers(t *testing.T) {
	t.Cleanup(func() { SetSidebarMCPServers(nil) })
	SetSidebarMCPServers([]api.MCPStatus{{Name: "old", Status: "connected"}})
	s := newShell(t, Options{})
	RegisterSidebarMCPEffects(s.runner, mcpFake{err: errors.New("core down")})
	msgs := s.runner.Custom[EffSidebarMCP](context.Background(), store.NewEffect(EffSidebarMCP))
	if len(msgs) != 1 || msgs[0].(SidebarMCPLoaded).Err == "" {
		t.Fatalf("messages %v", msgs)
	}
	s.SendAll(msgs...)
	if got := SidebarMCPServers(); len(got) != 1 || got[0].Name != "old" {
		t.Fatalf("cache %+v", got)
	}
}

func TestSidebarMCPReadsAgainWhenADialogCloses(t *testing.T) {
	st := store.NewState()
	st.Route = store.Route{Kind: store.RouteSession, SessionID: "a"}
	_, effs := store.Reduce(st, store.DialogClosed{})
	found := false
	for _, e := range effs {
		found = found || e.Kind == EffSidebarMCP
	}
	if !found {
		t.Fatalf("effects %v", effs)
	}
	st.Route = store.Route{Kind: store.RouteHome}
	if _, effs = store.Reduce(st, store.DialogClosed{}); len(effs) != 0 {
		t.Fatalf("home read the servers: %v", effs)
	}
}
