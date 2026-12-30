package app

import (
	"context"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

type fakeExt struct{}

func (fakeExt) MCP(context.Context) ([]api.MCPStatus, error) {
	return []api.MCPStatus{{Name: "fs", Status: "connected", Tools: 2}}, nil
}
func (fakeExt) File(context.Context, string, string) (api.FileContent, error) {
	return api.FileContent{}, context.DeadlineExceeded
}

func extHarness(t *testing.T) (*coreHarness, *statefiles.Store) {
	t.Helper()
	c := newCoreHarness(t, nil)
	reg := NewRegistry()
	RegisterCoreDialogs(reg, CoreDialogs{})
	fs := statefiles.NewMemory()
	RegisterExtendedDialogs(reg, c.runner, ExtendedDialogs{API: fakeExt{}, Stash: fs, NoColor: func() bool { return true }})
	c.Headless = NewHeadless(Options{Registry: reg, Runner: c.runner, Prefs: prefs.Default()}, 90, 30)
	return c, fs
}

func TestExtendedActionsOpenDialogs(t *testing.T) {
	for a, kind := range map[keys.Action]store.DialogKind{
		keys.ActJumpMessage: DialogJump, keys.ActSubagentPicker: DialogSubagents, keys.ActStashList: DialogStash,
		keys.ActErrorDetails: DialogErrorDetails, keys.ActProviderConnect: DialogProvider, keys.ActMCPList: DialogMCP,
	} {
		if rootDialogs[a] != kind {
			t.Errorf("%s opens %q, want %q", a, rootDialogs[a], kind)
		}
	}
}

func TestStashRestoresIntoComposer(t *testing.T) {
	c, fs := extHarness(t)
	fs.StashPush(statefiles.StashEntry{Text: "restore me"})
	c.open(DialogStash)
	c.press("enter")
	if c.topDialog() != "" || c.Model().env().Composer.Text() != "restore me" || len(fs.StashList()) != 0 {
		t.Fatalf("dialog=%q text=%q stash=%d", c.topDialog(), c.Model().env().Composer.Text(), len(fs.StashList()))
	}
}

func TestMCPListShowsServers(t *testing.T) {
	c, _ := extHarness(t)
	c.open(DialogMCP)
	if s := c.screen(); !strings.Contains(s, "fs") || !strings.Contains(s, "2 tools") {
		t.Fatalf("screen:\n%s", s)
	}
}

func TestJumpDialogOpensForRouteSession(t *testing.T) {
	c, _ := extHarness(t)
	c.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	messageState(c)
	c.open(DialogJump)
	if c.topDialog() != DialogJump || !strings.Contains(c.screen(), "second") {
		t.Fatalf("dialog=%q\n%s", c.topDialog(), c.screen())
	}
}

func TestLoadImageFallsBackToLocalPartial(t *testing.T) {
	got := loadImage(context.Background(), fakeExt{}, "s1", "/nonexistent/x.png", 2)
	if got.Index != 2 || !got.Partial || len(got.Data) != 0 || got.Err == "" {
		t.Fatalf("got %+v", got)
	}
	_ = dialogs.KindImage
	_ = wire.SessionInfo{}
}
