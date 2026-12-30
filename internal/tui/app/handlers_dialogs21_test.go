package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// fake21 is a Dialogs21API that records its calls.
type fake21 struct {
	calls       []string
	forkErr     error
	removeErr   error
	exportErr   error
	removeForce []bool
}

func (f *fake21) rec(s string) { f.calls = append(f.calls, s) }

func (f *fake21) AllSessions(context.Context) ([]wire.SessionInfo, error) {
	f.rec("sessions")
	return []wire.SessionInfo{{ID: "s1", Title: "One", TimeUpdated: 5}}, nil
}
func (f *fake21) Projects(context.Context) ([]api.Project, error) {
	f.rec("projects")
	return nil, errors.New("down")
}
func (f *fake21) Skills(context.Context) ([]api.SkillInfo, error) {
	return []api.SkillInfo{{Name: "review", Enabled: true, Source: "project"}, {Name: "off", Enabled: false}}, nil
}
func (f *fake21) MCPConnectStatus(_ context.Context, n string) (api.MCPStatus, error) {
	f.rec("connect " + n)
	return api.MCPStatus{Name: n, Status: "connected", Tools: 4}, nil
}
func (f *fake21) MCPDisconnectStatus(_ context.Context, n string) (api.MCPStatus, error) {
	f.rec("disconnect " + n)
	return api.MCPStatus{}, &api.APIError{Status: 500, Message: "cannot stop"}
}
func (f *fake21) ActivateSkill(_ context.Context, id, n string) error {
	f.rec("skill " + id + " " + n)
	return nil
}
func (f *fake21) Fork(_ context.Context, id, msg string) (wire.SessionInfo, error) {
	f.rec("fork " + id + " " + msg)
	if f.forkErr != nil {
		return wire.SessionInfo{}, f.forkErr
	}
	return wire.SessionInfo{ID: "fork1", Title: "Forked"}, nil
}
func (f *fake21) Export(context.Context, string) (api.SessionExport, error) {
	if f.exportErr != nil {
		return api.SessionExport{}, f.exportErr
	}
	msg, _ := json.Marshal(wire.MessageWithParts{Message: wire.Message{ID: "m1", Role: "user"},
		Parts: []wire.Part{{Type: "text", Data: json.RawMessage(`{"text":"hello export"}`)}}})
	return api.SessionExport{Version: 1, Session: wire.SessionInfo{ID: "s1", Title: "T"}, Messages: []json.RawMessage{msg}}, nil
}
func (f *fake21) Worktrees(context.Context, string) ([]api.Worktree, error) {
	return []api.Worktree{{Directory: "/w/a", Branch: "a", Head: "123"}}, nil
}
func (f *fake21) CreateWorktree(_ context.Context, in api.WorktreeCreate) error {
	f.rec("create " + in.Branch)
	return nil
}
func (f *fake21) RemoveWorktree(_ context.Context, dir, _ string, force bool) error {
	f.rec("remove " + dir)
	f.removeForce = append(f.removeForce, force)
	if !force && f.removeErr != nil {
		return f.removeErr
	}
	return nil
}
func (f *fake21) SetSessionDirectory(_ context.Context, id, dir string) (wire.SessionInfo, error) {
	f.rec("dir " + id + " " + dir)
	return wire.SessionInfo{ID: id, Directory: dir}, nil
}
func (f *fake21) ShellRecord(context.Context, string) (api.ShellRecord, error) {
	return api.ShellRecord{Command: "make", Status: "exited", Size: 3}, nil
}
func (f *fake21) ShellOutputFrom(_ context.Context, _ string, cursor int64, _ int) (api.ShellOutputPage, error) {
	f.rec("output " + string(rune('0'+cursor)))
	return api.ShellOutputPage{Output: "abc", Cursor: 3, Size: 3}, nil
}

func harness21(t *testing.T, f *fake21) *Headless {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	r := &Runner{API: stubAPI21{}, Sleep: func(context.Context, time.Duration) error { return errors.New("toasts stay") }}
	RegisterDialogEffects21(r, f)
	h := NewHeadless(Options{Registry: NewRegistry(), Runner: r, Prefs: prefs.Default()}, 90, 30)
	return h
}

func openSession21(h *Headless) {
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	m := h.Model()
	m.st.Sessions["s1"] = &store.SessionState{
		Meta:  wire.SessionInfo{ID: "s1", ProjectID: "p1"},
		Order: []string{"u1"},
		Messages: map[string]*store.MessageState{"u1": {Meta: wire.Message{ID: "u1", Role: "user"},
			Parts: []store.PartState{{Part: wire.Part{Type: "text", Data: json.RawMessage(`{"text":"restore me"}`)}}}}},
	}
}

func top21(h *Headless) store.DialogKind {
	if d, ok := h.State().TopDialog(); ok {
		return d.Kind
	}
	return ""
}

func TestVariantCycleAndList(t *testing.T) {
	h := harness21(t, &fake21{})
	st := &h.Model().st
	st.Models.Models = []wire.ModelEntry{{ProviderID: "p", ModelID: "m", Name: "Model M", Efforts: []string{"low", "high"}}}
	st.Selection.Model = wire.ModelRef{ProviderID: "p", ModelID: "m"}
	var seq []string
	for i := 0; i < 4; i++ {
		h.Send(RunAction{keys.ActVariantCycle})
		seq = append(seq, h.State().Selection.Effort)
	}
	if strings.Join(seq, ",") != "low,high,,low" {
		t.Fatalf("cycle %v", seq)
	}
	if ts := h.State().Toasts; len(ts) == 0 || !strings.Contains(ts[len(ts)-1].Text, "Variant: low") {
		t.Fatalf("toasts %+v", ts)
	}
	h.Send(RunAction{keys.ActVariantList})
	if top21(h) != dialogs.KindVariant {
		t.Fatalf("top %q", top21(h))
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyHome})
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if h.State().Selection.Effort != "" || top21(h) != "" {
		t.Fatalf("effort %q top %q", h.State().Selection.Effort, top21(h))
	}
}

func TestVariantActionsWithoutLevelsToast(t *testing.T) {
	h := harness21(t, &fake21{})
	st := &h.Model().st
	st.Models.Models = []wire.ModelEntry{{ProviderID: "p", ModelID: "m", Name: "Model M"}}
	st.Selection = store.ModelSelection{Model: wire.ModelRef{ProviderID: "p", ModelID: "m"}, Effort: "keep"}
	for _, a := range []keys.Action{keys.ActVariantCycle, keys.ActVariantList} {
		h.Send(RunAction{a})
		ts := h.State().Toasts
		if len(ts) == 0 || ts[len(ts)-1].Text != "No variants for Model M" || ts[len(ts)-1].Level != store.ToastInfo {
			t.Fatalf("%s: toasts %+v", a, ts)
		}
	}
	if h.State().Selection.Effort != "keep" || top21(h) != "" {
		t.Fatal("selection must not change and no dialog opens")
	}
}

func TestForkDialogOpensForkAndRestoresText(t *testing.T) {
	f := &fake21{}
	h := harness21(t, f)
	openSession21(h)
	h.Send(RunAction{keys.ActForkDialog})
	if top21(h) != dialogs.KindFork {
		t.Fatalf("top %q", top21(h))
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyDown}) // the first user message
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(f.calls) != 1 || f.calls[0] != "fork s1 u1" {
		t.Fatalf("calls %v", f.calls)
	}
	if r := h.State().Route; r.Kind != store.RouteSession || r.SessionID != "fork1" {
		t.Fatalf("route %+v", r)
	}
	if got := h.Model().Composer().Text(); got != "restore me" {
		t.Fatalf("composer %q", got)
	}
	ts := h.State().Toasts
	if len(ts) == 0 || ts[len(ts)-1].Text != "Forked session" || ts[len(ts)-1].Level != store.ToastSuccess {
		t.Fatalf("toasts %+v", ts)
	}
}

func TestForkFailureShowsErrorToast(t *testing.T) {
	f := &fake21{forkErr: &api.APIError{Status: 409, Message: "session is busy"}}
	h := harness21(t, f)
	openSession21(h)
	h.Send(RunAction{keys.ActForkDialog})
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // full session
	if top21(h) != "" || h.State().Route.SessionID != "s1" {
		t.Fatalf("top %q route %+v", top21(h), h.State().Route)
	}
	ts := h.State().Toasts
	if len(ts) == 0 || ts[len(ts)-1].Level != store.ToastError || !strings.Contains(ts[len(ts)-1].Text, "session is busy") {
		t.Fatalf("toasts %+v", ts)
	}
}

func TestSkillPickerHomeInsertsAndSessionActivates(t *testing.T) {
	f := &fake21{}
	h := harness21(t, f)
	h.Send(RunAction{keys.ActSkillPicker})
	if !strings.Contains(screen(h, 90, 30), "review") || strings.Contains(screen(h, 90, 30), "off") {
		t.Fatalf("only enabled skills:\n%s", screen(h, 90, 30))
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := h.Model().Composer().Text(); got != "/review " || len(f.calls) != 0 {
		t.Fatalf("composer %q calls %v", got, f.calls)
	}
	h.Model().Composer().SetText("")
	openSession21(h)
	h.Send(RunAction{keys.ActSkillPicker})
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(f.calls) != 1 || f.calls[0] != "skill s1 review" {
		t.Fatalf("calls %v", f.calls)
	}
	if ts := h.State().Toasts; len(ts) == 0 || !strings.Contains(ts[len(ts)-1].Text, "review") {
		t.Fatalf("toast %+v", ts)
	}
}

func TestExportWritesFileAndShowsResult(t *testing.T) {
	h := harness21(t, &fake21{})
	openSession21(h)
	h.Send(RunAction{keys.ActExport})
	if top21(h) != dialogs.KindExportOptions {
		t.Fatalf("top %q", top21(h))
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	d, ok := h.State().TopDialog()
	if !ok || d.Kind != dialogs.KindExportResult || d.Args["error"] != "" {
		t.Fatalf("top %+v", d)
	}
	b, err := os.ReadFile(d.Args["path"])
	if err != nil || !strings.Contains(string(b), "hello export") {
		t.Fatalf("file %q: %v", b, err)
	}
	if d.Args["size"] == "" || !strings.Contains(screen(h, 90, 30), "File: ") {
		t.Fatalf("result screen:\n%s", screen(h, 90, 30))
	}
}

func TestExportFailureShowsErrorResult(t *testing.T) {
	h := harness21(t, &fake21{exportErr: &api.APIError{Status: 500, Message: "no space"}})
	openSession21(h)
	h.Send(RunAction{keys.ActExport})
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	d, _ := h.State().TopDialog()
	if d.Kind != dialogs.KindExportResult || !strings.Contains(d.Args["error"], "no space") {
		t.Fatalf("top %+v", d)
	}
}

func TestExportNeedsASession(t *testing.T) {
	h := harness21(t, &fake21{})
	h.Send(RunAction{keys.ActExport})
	if ts := h.State().Toasts; top21(h) != "" || len(ts) == 0 || !strings.Contains(ts[0].Text, "session") {
		t.Fatalf("top %q toasts %+v", top21(h), ts)
	}
}

func TestOpenDialogOpensSessionAndLoads(t *testing.T) {
	f := &fake21{}
	h := harness21(t, f)
	h.Send(RunAction{keys.ActOpenRecent})
	if top21(h) != dialogs.KindOpen || len(f.calls) != 2 {
		t.Fatalf("top %q calls %v", top21(h), f.calls)
	}
	out := screen(h, 90, 30)
	if !strings.Contains(out, "One") || !strings.Contains(out, "down") {
		t.Fatalf("a failed group shows its error and the loaded group stays:\n%s", out)
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if r := h.State().Route; r.Kind != store.RouteSession || r.SessionID != "s1" {
		t.Fatalf("route %+v", r)
	}
}

func TestWorkspacesSwitchAndRemoveWithForce(t *testing.T) {
	f := &fake21{removeErr: &api.APIError{Status: 409, Message: "the worktree has uncommitted changes"}}
	h := harness21(t, f)
	openSession21(h)
	h.Send(RunAction{keys.ActWorkspaces})
	if top21(h) != dialogs.KindWorkspaces || !strings.Contains(screen(h, 90, 30), "/w/a") {
		t.Fatalf("top %q\n%s", top21(h), screen(h, 90, 30))
	}
	h.Send(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	h.Send(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if !strings.Contains(screen(h, 90, 30), "uncommitted changes") || len(f.removeForce) != 1 || f.removeForce[0] {
		t.Fatalf("first call, then the second confirmation:\n%s", screen(h, 90, 30))
	}
	h.Send(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if len(f.removeForce) != 2 || !f.removeForce[1] {
		t.Fatalf("force calls %v", f.removeForce)
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	if top21(h) != "" {
		t.Fatalf("top %q", top21(h))
	}
}

func TestWorkspacesSelectSetsSessionDirectory(t *testing.T) {
	f := &fake21{}
	h := harness21(t, f)
	openSession21(h)
	h.Send(RunAction{keys.ActWorkspaces})
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(f.calls) != 1 || f.calls[0] != "dir s1 /w/a" {
		t.Fatalf("calls %v", f.calls)
	}
	if got := h.State().Sessions["s1"].Meta.Directory; got != "/w/a" {
		t.Fatalf("directory %q", got)
	}
}

func TestWorktreeNameCreatesWithSlug(t *testing.T) {
	f := &fake21{}
	h := harness21(t, f)
	openSession21(h)
	h.Send(RunAction{keys.ActWorktreeCreate})
	if top21(h) != dialogs.KindWorktreeName {
		t.Fatalf("top %q", top21(h))
	}
	for _, r := range "Fix Login!" {
		h.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(f.calls) != 1 || f.calls[0] != "create fix-login" {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestMCPToggleThroughTheList(t *testing.T) {
	f := &fake21{}
	t.Setenv("HOME", t.TempDir())
	r := &Runner{API: stubAPI21{}, Sleep: func(context.Context, time.Duration) error { return errors.New("toasts stay") }}
	reg := NewRegistry()
	RegisterExtendedDialogs(reg, r, ExtendedDialogs{API: fakeMCP21{}})
	RegisterDialogEffects21(r, f)
	h := NewHeadless(Options{Registry: reg, Runner: r, Prefs: prefs.Default()}, 90, 30)
	h.Send(RunAction{keys.ActMCPList})
	h.Send(tea.KeyPressMsg{Code: tea.KeyTab})
	if len(f.calls) != 1 || f.calls[0] != "disconnect fs" {
		t.Fatalf("calls %v", f.calls)
	}
	if out := screen(h, 90, 30); !strings.Contains(out, "cannot stop") || !strings.Contains(out, "connected") {
		t.Fatalf("the Core message shows and the status stays:\n%s", out)
	}
}

type fakeMCP21 struct{ fakeExt }

func (fakeMCP21) MCP(context.Context) ([]api.MCPStatus, error) {
	return []api.MCPStatus{{Name: "fs", Status: "connected", Tools: 2, Auth: "none"}}, nil
}

func TestEnsureEffects21Wraps(t *testing.T) {
	m := New(Options{Runner: &Runner{API: &lazyAPI21{}}})
	m.ensureEffects21()
	if _, ok := m.runner.(*runner21); !ok {
		t.Fatalf("runner %T", m.runner)
	}
	m.ensureEffects21()
	r, ok := m.runner.(*runner21)
	if !ok {
		t.Fatal("wrapped twice or lost")
	}
	if _, ok := r.next.(*Runner); !ok {
		t.Fatalf("next %T", r.next)
	}
	// Registered effects are left alone.
	plain := &Runner{API: &lazyAPI21{}}
	RegisterDialogEffects21(plain, &fake21{})
	m = New(Options{Runner: plain})
	m.ensureEffects21()
	if m.runner != EffectRunner(plain) {
		t.Fatal("registered runner must stay")
	}
}

// lazyAPI21 is a runner API that also satisfies Dialogs21API.
type lazyAPI21 struct{ fake21 }

func (*lazyAPI21) Messages(context.Context, string) ([]wire.MessageWithParts, error) { return nil, nil }
func (*lazyAPI21) Permissions(context.Context) ([]wire.PermissionRequest, error)     { return nil, nil }
func (*lazyAPI21) Questions(context.Context) ([]wire.QuestionRequest, error)         { return nil, nil }
func (*lazyAPI21) ReplyPermission(context.Context, string, string, wire.PermissionReply) error {
	return nil
}
func (*lazyAPI21) ReplyQuestion(context.Context, string, string, [][]string) error { return nil }
func (*lazyAPI21) PatchConfig(context.Context, map[string]any) (api.Config, error) {
	return api.Config{}, nil
}

// stubAPI21 is the Runner API of the tests: it answers nothing.
type stubAPI21 struct{}

func (stubAPI21) Messages(context.Context, string) ([]wire.MessageWithParts, error) { return nil, nil }
func (stubAPI21) Permissions(context.Context) ([]wire.PermissionRequest, error)     { return nil, nil }
func (stubAPI21) Questions(context.Context) ([]wire.QuestionRequest, error)         { return nil, nil }
func (stubAPI21) AllSessions(context.Context) ([]wire.SessionInfo, error)           { return nil, nil }
func (stubAPI21) ReplyPermission(context.Context, string, string, wire.PermissionReply) error {
	return nil
}
func (stubAPI21) ReplyQuestion(context.Context, string, string, [][]string) error { return nil }
func (stubAPI21) PatchConfig(context.Context, map[string]any) (api.Config, error) {
	return api.Config{}, nil
}

type bigShell21 struct{ fake21 }

func (bigShell21) ShellRecord(context.Context, string) (api.ShellRecord, error) {
	return api.ShellRecord{Command: "make", Status: "running", Size: 200 * 1024}, nil
}
func (b *bigShell21) ShellOutputFrom(_ context.Context, _ string, cursor int64, _ int) (api.ShellOutputPage, error) {
	b.rec("cursor " + strconvItoa(cursor))
	return api.ShellOutputPage{Output: "tail", Cursor: 200 * 1024}, nil
}

func strconvItoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestShellPollFirstReadTakesLast64KiB(t *testing.T) {
	b := &bigShell21{}
	fx := &fx21{api: b, now: func() int64 { return 1 }}
	out := fx.shellPoll(context.Background(), store.NewEffect(dialogs.EffShellPoll, "id", "sh", "cursor", "", "delay_ms", "0"))
	res := out[0].(dialogs.ShellPolled)
	if !res.First || !res.Omitted || res.Output != "tail" || res.Status != "running" {
		t.Fatalf("%+v", res)
	}
	if want := "cursor " + strconvItoa(200*1024-dialogs.ShellOutputLimit); b.calls[0] != want {
		t.Fatalf("read %q, want %q", b.calls[0], want)
	}
	out = fx.shellPoll(context.Background(), store.NewEffect(dialogs.EffShellPoll, "id", "sh", "cursor", "204800", "delay_ms", "0"))
	if res := out[0].(dialogs.ShellPolled); res.First || res.Omitted || b.calls[1] != "cursor 204800" {
		t.Fatalf("%+v %v", res, b.calls)
	}
}

func TestMCPToggleEffectReportsCoreMessage(t *testing.T) {
	fx := &fx21{api: &fake21{}, now: func() int64 { return 1 }}
	out := fx.mcpToggle(context.Background(), store.NewEffect(dialogs.EffMCPToggle, "name", "fs", "op", "connect"))
	if r := out[0].(dialogs.MCPToggled); r.Err != "" || r.Server.Status != "connected" || r.Server.Tools != 4 {
		t.Fatalf("%+v", r)
	}
	out = fx.mcpToggle(context.Background(), store.NewEffect(dialogs.EffMCPToggle, "name", "fs", "op", "disconnect"))
	if r := out[0].(dialogs.MCPToggled); r.Err != "cannot stop" {
		t.Fatalf("%+v", r)
	}
}
