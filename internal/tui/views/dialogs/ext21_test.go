package dialogs

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func press(t *testing.T, chord string) Key {
	t.Helper()
	c, err := keys.ParseChord(chord)
	if err != nil {
		t.Fatal(err)
	}
	return Key{Chord: c}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"Fix the Bug!":        "fix-the-bug",
		"  --hello__World-- ": "hello-world",
		"a///b   c":           "a-b-c",
		"":                    "",
		"!!!":                 "",
		"Ünï Çode 42":         "n-ode-42",
		"already-a-slug":      "already-a-slug",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
		if again := Slug(Slug(in)); again != Slug(in) {
			t.Errorf("Slug is not idempotent for %q", in)
		}
	}
}

func TestSlugShape(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 500; i++ {
		var b strings.Builder
		for j := 0; j < rng.IntN(20); j++ {
			b.WriteRune(rune(32 + rng.IntN(95)))
		}
		s := Slug(b.String())
		if strings.HasPrefix(s, "-") || strings.HasSuffix(s, "-") || strings.Contains(s, "--") || s != strings.ToLower(s) {
			t.Fatalf("Slug(%q) = %q has a bad shape", b.String(), s)
		}
	}
}

func TestWorktreeBranchUsesGeneratedNameWhenEmpty(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 7))
	got := WorktreeBranch("?!?", rng)
	if got == "" || Slug(got) != got || strings.Count(got, "-") != 1 {
		t.Fatalf("generated %q", got)
	}
	if WorktreeBranch("My Branch", rng) != "my-branch" {
		t.Fatal("typed name must be converted")
	}
}

func TestWorktreeNameDialog(t *testing.T) {
	d := NewWorktreeName(store.State{}, "s1", "", rand.New(rand.NewPCG(3, 4)))
	for _, r := range "Add Login!" {
		d.Key(typed(string(r)))
	}
	res := d.Key(press(t, "enter"))
	a, ok := res.Value.(WorktreeCreateArgs)
	if !res.Done || !ok || a.Branch != "add-login" || a.SessionID != "s1" {
		t.Fatalf("%+v", res)
	}
	d = NewWorktreeName(store.State{}, "s1", "", rand.New(rand.NewPCG(3, 4)))
	d.Key(press(t, KeyGenerateName))
	if Slug(d.Value()) != d.Value() || !strings.Contains(d.Value(), "-") {
		t.Fatalf("generate name filled %q", d.Value())
	}
}

func TestVariantCycle(t *testing.T) {
	levels := []string{"low", "medium", "high"}
	var seq []string
	cur := ""
	for i := 0; i < 5; i++ {
		cur = NextVariant(levels, cur)
		seq = append(seq, cur)
	}
	if got := strings.Join(seq, ","); got != "low,medium,high,,low" {
		t.Fatalf("cycle %q", got)
	}
	if NextVariant(nil, "low") != "" {
		t.Fatal("no levels keeps default")
	}
	if NextVariant(levels, "default") != "low" || NextVariant(levels, "unknown") != "low" {
		t.Fatal("default and unknown levels start the cycle")
	}
	if got := VariantLevels(wire.ModelEntry{Efforts: []string{"default", "low", "low", "high"}}); strings.Join(got, ",") != "low,high" {
		t.Fatalf("levels %v", got)
	}
}

func variantState() store.State {
	st := store.NewState()
	st.Models.Models = []wire.ModelEntry{{ProviderID: "p", ModelID: "m", Name: "Model M", Efforts: []string{"low", "high"}}}
	st.Selection = store.ModelSelection{Model: wire.ModelRef{ProviderID: "p", ModelID: "m"}, Effort: "high"}
	return st
}

func TestVariantListMarksCurrentAndChooses(t *testing.T) {
	d := NewVariantList(variantState())
	out := strings.Join(d.Render(40, 10), "\n")
	if !strings.Contains(out, "Select variant") || !strings.Contains(out, "Default") || !strings.Contains(out, "● high") {
		t.Fatalf("render:\n%s", out)
	}
	res := d.Key(press(t, "enter")) // the cursor starts on the current level
	if v, ok := res.Value.(VariantChosen); !res.Accepted || !ok || v.Effort != "high" {
		t.Fatalf("%+v", res)
	}
	d = NewVariantList(variantState())
	d.Key(press(t, "home"))
	if v := d.Key(press(t, "enter")).Value.(VariantChosen); v.Effort != "" {
		t.Fatalf("default variant is %q", v.Effort)
	}
}

func exportFixture() ExportData {
	text := func(s string) json.RawMessage { b, _ := json.Marshal(map[string]string{"text": s}); return b }
	tool, _ := json.Marshal(map[string]any{"tool": "read", "status": "completed",
		"input": map[string]string{"path": "a.go"}, "output": "package a"})
	return ExportData{Version: 1,
		Session: wire.SessionInfo{ID: "s1", Title: "Fix bug", TimeCreated: 1_700_000_000_000},
		Messages: []wire.MessageWithParts{
			{Message: wire.Message{ID: "m1", Role: "user", TimeCreated: 1_700_000_001_000},
				Parts: []wire.Part{{Type: "text", Data: text("Please fix it")}}},
			{Message: wire.Message{ID: "m2", Role: "assistant", ModelID: "gpt", TimeCreated: 1_700_000_002_000},
				Parts: []wire.Part{
					{Type: "reasoning", Data: text("hmm")},
					{Type: "tool", Data: tool, TimeCreated: 5},
					{Type: "text", Data: text("Done")},
				}},
		}}
}

func TestExportRenderMarkdownOptions(t *testing.T) {
	d := exportFixture()
	plain := string(ExportRender(d, ExportOptions{Format: ExportMarkdown}))
	for _, want := range []string{"# Fix bug", "## User", "Please fix it", "## Assistant (gpt)", "Done"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q in\n%s", want, plain)
		}
	}
	for _, no := range []string{"Thinking", "Tool: read", "UTC"} {
		if strings.Contains(plain, no) {
			t.Errorf("unexpected %q in\n%s", no, plain)
		}
	}
	full := string(ExportRender(d, ExportOptions{Format: ExportMarkdown, Thinking: true, ToolDetail: true, Timestamps: true}))
	for _, want := range []string{"_Thinking:_", "> hmm", "**Tool: read** (completed)", "package a", "2023-11-14"} {
		if !strings.Contains(full, want) {
			t.Errorf("missing %q in\n%s", want, full)
		}
	}
}

func TestExportRenderJSONOptions(t *testing.T) {
	d := exportFixture()
	var doc struct {
		Session  map[string]any `json:"session"`
		Messages []struct {
			Message map[string]any   `json:"message"`
			Parts   []map[string]any `json:"parts"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(ExportRender(d, ExportOptions{Format: ExportJSON}), &doc); err != nil {
		t.Fatal(err)
	}
	if n := len(doc.Messages[1].Parts); n != 1 {
		t.Fatalf("thinking and tool parts must be dropped, got %d parts", n)
	}
	if _, has := doc.Session["time_created"]; has {
		t.Fatal("times must be dropped without timestamps")
	}
	if err := json.Unmarshal(ExportRender(d, ExportOptions{Format: ExportJSON, Thinking: true, ToolDetail: true, Timestamps: true}), &doc); err != nil {
		t.Fatal(err)
	}
	if n := len(doc.Messages[1].Parts); n != 3 {
		t.Fatalf("all parts expected, got %d", n)
	}
	if _, has := doc.Messages[0].Message["time_created"]; !has {
		t.Fatal("times must stay with timestamps")
	}
}

func TestExportRenderIsPure(t *testing.T) {
	d := exportFixture()
	for _, f := range []string{ExportMarkdown, ExportJSON} {
		o := ExportOptions{Format: f, Thinking: true, ToolDetail: true, Timestamps: true}
		a, b := ExportRender(d, o), ExportRender(d, o)
		if string(a) != string(b) || len(a) == 0 {
			t.Fatalf("%s: not repeatable", f)
		}
	}
	if (ExportOptions{Format: "bogus"}).Ext() != ".md" || (ExportOptions{Format: ExportJSON}).Ext() != ".json" {
		t.Fatal("extension")
	}
}

func TestExportOptionsDialogKeepsLastOptions(t *testing.T) {
	lastExport.ok = false
	t.Cleanup(func() { lastExport.ok = false })
	d := NewExportOptions(store.State{}, "s1")
	if d.Options() != DefaultExportOptions() {
		t.Fatalf("initial %+v", d.Options())
	}
	d.Key(press(t, "space")) // format -> json
	d.Key(press(t, "down"))
	d.Key(press(t, "space")) // thinking on
	res := d.Key(press(t, "enter"))
	o, ok := res.Value.(ExportOptions)
	if !res.Accepted || !ok || o.Format != ExportJSON || !o.Thinking {
		t.Fatalf("%+v", res)
	}
	e, _ := Lookup(KindExportOptions)
	ent := e(Env{State: store.State{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}}}, store.DialogState{Kind: KindExportOptions})
	fu := ent.Done(Env{}, res)
	if len(fu.Effects) != 1 || fu.Effects[0].Args["format"] != "json" || fu.Effects[0].Args["thinking"] != "1" {
		t.Fatalf("effects %+v", fu.Effects)
	}
	if got := LastExportOptions(); got != o {
		t.Fatalf("last options %+v, want %+v", got, o)
	}
	if again := NewExportOptions(store.State{}, "s1"); again.Options() != o {
		t.Fatal("the dialog must start from the last options")
	}
}

func TestExportResultDialog(t *testing.T) {
	d := NewExportResult(store.State{}, "/tmp/x.md", 42, "")
	out := strings.Join(d.Render(60, 10), "\n")
	if !strings.Contains(out, "/tmp/x.md") || !strings.Contains(out, "42 bytes") || !strings.Contains(out, "Copy path") {
		t.Fatalf("render:\n%s", out)
	}
	d.Key(press(t, "enter")) // Copy path is the first action
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffCopyText || em.Effects[0].Args["text"] != "/tmp/x.md" {
		t.Fatalf("effects %+v", em.Effects)
	}
	failed := NewExportResult(store.State{}, "", 0, "disk full")
	if out := strings.Join(failed.Render(60, 10), "\n"); !strings.Contains(out, "disk full") || strings.Contains(out, "Copy path") {
		t.Fatalf("failure render:\n%s", out)
	}
}

func TestSessionListPins(t *testing.T) {
	SetPinStore(statefiles.NewMemoryPins())
	t.Cleanup(func() { SetPinStore(nil) })
	st := store.NewState()
	for i, id := range []string{"a", "b", "c"} {
		st.SessionList = append(st.SessionList, store.SessionSummary{ID: id, Title: "t" + id, TimeUpdated: int64(100 - i)})
	}
	d := NewSessionList(st, time.UnixMilli(1000))
	d.list.cursor = 2 // c
	d.Key(press(t, KeyPinSession))
	d.list.cursor = 1 // b is second now
	for i, id := range d.IDs() {
		if id == "b" {
			d.list.cursor = i
		}
	}
	d.Key(press(t, KeyPinSession))
	if got := strings.Join(d.IDs(), ""); got != "cba" {
		t.Fatalf("order %q, pinned must come first in pin order", got)
	}
	if got := strings.Join(Pins().List(), ""); got != "cb" {
		t.Fatalf("pins %q", got)
	}
	out := strings.Join(d.Render(60, 12), "\n")
	if !strings.Contains(out, PinnedHeading) || !strings.Contains(out, PinMark+" tc") {
		t.Fatalf("render:\n%s", out)
	}
	// A reload from the Core without b drops its pin.
	d.Update(SessionsListed{Sessions: []wire.SessionInfo{{ID: "a"}, {ID: "c"}}})
	if got := strings.Join(Pins().List(), ""); got != "c" {
		t.Fatalf("pins after reload %q", got)
	}
	// Toggling again unpins.
	d.list.cursor = 0
	d.Key(press(t, KeyPinSession))
	if len(Pins().List()) != 0 {
		t.Fatal("second press must unpin")
	}
}

func TestPinnedFirst(t *testing.T) {
	got := PinnedFirst([]string{"a", "b", "c", "d"}, []string{"d", "x", "b"})
	if strings.Join(got, "") != "dbac" {
		t.Fatalf("%v", got)
	}
}

func TestMCPToggle(t *testing.T) {
	d := NewMCPListFor(store.State{})
	d.Drain()
	d.Update(MCPLoaded{Servers: []MCPServer{
		{Name: "a", Status: "connected", Tools: 3, Auth: "none"},
		{Name: "b", Status: "disabled", Auth: "none"},
		{Name: "c", Status: "disconnected", Auth: "required"},
		{Name: "d", Status: "failed", Error: "boom", Auth: "none"},
	}})
	for _, tc := range []struct {
		s    MCPServer
		tok  string
		text string
		op   string
	}{
		{MCPServer{Status: "connected"}, "success", "connected", MCPOpDisconnect},
		{MCPServer{Status: "failed"}, "error", "failed", MCPOpConnect},
		{MCPServer{Status: "disconnected", Auth: "required"}, "warning", "needs authentication", MCPOpConnect},
		{MCPServer{Status: "disabled"}, "text-weak", "disabled", MCPOpConnect},
		{MCPServer{Status: "connecting"}, "warning", "connecting", ""},
	} {
		if string(MCPStatusToken(tc.s)) != tc.tok || MCPStatusText(tc.s) != tc.text || MCPToggleOp(tc.s) != tc.op {
			t.Errorf("%+v: token %s text %q op %q", tc.s, MCPStatusToken(tc.s), MCPStatusText(tc.s), MCPToggleOp(tc.s))
		}
	}
	d.Key(press(t, KeyMCPToggle)) // cursor on a: connected -> disconnect
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Args["op"] != MCPOpDisconnect || em.Effects[0].Args["name"] != "a" {
		t.Fatalf("effects %+v", em.Effects)
	}
	if out := strings.Join(d.Render(70, 14), "\n"); !strings.Contains(out, "connecting") {
		t.Fatalf("a connecting state must show:\n%s", out)
	}
	d.Key(press(t, KeyMCPToggle)) // a second press while running does nothing
	if len(d.Drain().Effects) != 0 {
		t.Fatal("toggle while connecting")
	}
	d.Update(MCPToggled{Name: "a", Err: "denied"})
	out := strings.Join(d.Render(70, 14), "\n")
	if !strings.Contains(out, "denied") || !strings.Contains(out, "connected, 3 tools") {
		t.Fatalf("failure keeps the previous status and shows the message:\n%s", out)
	}
	d.Update(MCPToggled{Name: "a", Server: MCPServer{Name: "a", Status: "disabled"}})
	if out := strings.Join(d.Render(70, 14), "\n"); strings.Contains(out, "denied") {
		t.Fatalf("success clears the message:\n%s", out)
	}
}

func TestOpenDialogGroups(t *testing.T) {
	now := time.UnixMilli(10_000_000)
	st := store.NewState()
	st.Pending["s9"] = 2
	d := NewOpenDialog(st, now)
	if em := d.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffOpenLoad {
		t.Fatalf("effects %+v", em.Effects)
	}
	var sessions []wire.SessionInfo
	for i := 0; i < 12; i++ {
		sessions = append(sessions, wire.SessionInfo{ID: "s" + string(rune('a'+i)), Title: "T" + string(rune('a'+i)), TimeUpdated: int64(1000 + i)})
	}
	sessions = append(sessions, wire.SessionInfo{ID: "s9", Title: "Busy one", TimeUpdated: 99999, Busy: true})
	var projects []OpenProject
	for i := 0; i < 10; i++ {
		projects = append(projects, OpenProject{ID: "p" + string(rune('a'+i)), Name: "P" + string(rune('a'+i)), Root: "/r", Updated: int64(i)})
	}
	d.Update(OpenLoaded{Sessions: sessions, Projects: projects})
	ids := d.IDs()
	var ns, np int
	for _, id := range ids {
		if id[0] == 's' {
			ns++
		} else {
			np++
		}
	}
	if ns != OpenGroupLimit || np != OpenGroupLimit || ids[0] != "s:s9" {
		t.Fatalf("ids %v", ids)
	}
	out := strings.Join(d.Render(80, 30), "\n")
	for _, want := range []string{OpenSessionsHeading, OpenProjectsHeading, "busy", "2 pending"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	typeInto(d, "Pj")
	if got := d.IDs(); len(got) != 1 || got[0] != "p:pj" {
		t.Fatalf("filter %v", got)
	}
	res := d.Key(press(t, "enter"))
	if p, ok := res.Value.(OpenPicked); !ok || p.ProjectID != "pj" {
		t.Fatalf("%+v", res)
	}
}

func TestOpenDialogKeepsLoadedGroupOnFailure(t *testing.T) {
	d := NewOpenDialog(store.NewState(), time.UnixMilli(5000))
	d.Drain()
	d.Update(OpenLoaded{Sessions: []wire.SessionInfo{{ID: "x", Title: "X", TimeUpdated: 1}}})
	d.Update(OpenLoaded{ProjectsErr: "HTTP 500"})
	d.Update(OpenLoaded{Sessions: []wire.SessionInfo{{ID: "y", Title: "Y", TimeUpdated: 1}}, ProjectsErr: "HTTP 500"})
	out := strings.Join(d.Render(80, 12), "\n")
	if !strings.Contains(out, "HTTP 500") || !strings.Contains(out, "ctrl+r retry") || !strings.Contains(out, "Y") {
		t.Fatalf("render:\n%s", out)
	}
	d.Key(press(t, "ctrl+r"))
	if em := d.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffOpenLoad {
		t.Fatalf("retry effects %+v", em.Effects)
	}
	res := d.Key(press(t, "enter"))
	if p, ok := res.Value.(OpenPicked); !ok || p.SessionID != "y" {
		t.Fatalf("%+v", res)
	}
}

func forkState() store.State {
	st := store.NewState()
	st.Sessions["s1"] = &store.SessionState{
		Order: []string{"u1", "a1", "u2", "a2", "u3"},
		Messages: map[string]*store.MessageState{
			"u1": textMsg("u1", "user", "first\nmore", 1), "a1": textMsg("a1", "assistant", "x", 2),
			"u2": textMsg("u2", "user", "second", 3), "a2": textMsg("a2", "assistant", "y", 4),
			"u3": textMsg("u3", "user", "third", 5),
		},
	}
	return st
}

func TestForkRowsNewestFirstAndHideReverted(t *testing.T) {
	st := forkState()
	var ids []string
	for _, r := range ForkRows(st, "s1") {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, ",") != "u3,u2,u1" {
		t.Fatalf("rows %v", ids)
	}
	st.Sessions["s1"].Reverted = &wire.Revert{MessageID: "u2"}
	ids = nil
	for _, r := range ForkRows(st, "s1") {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, ",") != "u1" {
		t.Fatalf("rows after revert %v", ids)
	}
}

func TestForkDialogPick(t *testing.T) {
	d := NewForkDialog(forkState(), "s1", time.UnixMilli(10_000))
	out := strings.Join(d.Render(50, 10), "\n")
	if !strings.Contains(out, "Full session") || strings.Index(out, "third") > strings.Index(out, "first") {
		t.Fatalf("render:\n%s", out)
	}
	res := d.Key(press(t, "enter"))
	if p := res.Value.(ForkPicked); p.MessageID != "" || p.Text != "" {
		t.Fatalf("full session %+v", p)
	}
	d.Key(press(t, "down"))
	d.Key(press(t, "down"))
	d.Key(press(t, "down"))
	p := d.Key(press(t, "enter")).Value.(ForkPicked)
	if p.MessageID != "u1" || p.Text != "first\nmore" {
		t.Fatalf("%+v", p)
	}
}

func TestShellOutputPolling(t *testing.T) {
	d := NewShellOutput(store.State{}, "sh", "make test")
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffShellPoll || em.Effects[0].Args["cursor"] != "" {
		t.Fatalf("first read %+v", em.Effects)
	}
	d.Update(ShellPolled{ID: "other", Status: "running", Output: "no"})
	d.Update(ShellPolled{ID: "sh", First: true, Omitted: true, Status: "running", Output: "line1\n", Cursor: 6})
	em = d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Args["cursor"] != "6" || em.Effects[0].Args["delay_ms"] != "1000" {
		t.Fatalf("poll %+v", em.Effects)
	}
	d.Update(ShellPolled{ID: "sh", Status: "running", Output: "line2\n", Cursor: 12})
	d.Drain()
	out := strings.Join(d.Render(60, 12), "\n")
	for _, want := range []string{"$ make test", "running", OmittedLine, "line1", "line2"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	exit := 2
	d.Update(ShellPolled{ID: "sh", Status: "exited", ExitCode: &exit, Output: "bye\n", Cursor: 16})
	if d.Polling() || len(d.Drain().Effects) != 0 {
		t.Fatal("polling must stop when the shell exits")
	}
	if !strings.Contains(strings.Join(d.Render(60, 12), "\n"), "exited (exit 2)") {
		t.Fatal("exit status")
	}
	d.Key(typed("c"))
	if em := d.Drain(); len(em.Effects) != 1 || em.Effects[0].Args["text"] != "make test" {
		t.Fatalf("copy command %+v", em.Effects)
	}
	if out := strings.Join(d.Render(60, 12), "\n"); !strings.Contains(out, "Copied") {
		t.Fatalf("footer:\n%s", out)
	}
	d.Key(typed("y"))
	if em := d.Drain(); em.Effects[0].Args["text"] != d.Text() {
		t.Fatalf("copy output %+v", em.Effects)
	}
}

func TestShellOutputKeepsLast64KiB(t *testing.T) {
	big := strings.Repeat("é", ShellOutputLimit) // 2 bytes each
	b, cut := TrimTail([]byte(big), ShellOutputLimit)
	if !cut || len(b) > ShellOutputLimit || !strings.HasPrefix(string(b), "é") || len(b)%2 != 0 {
		t.Fatalf("len %d cut %v", len(b), cut)
	}
	d := NewShellOutput(store.State{}, "sh", "c")
	d.Drain()
	d.Update(ShellPolled{ID: "sh", First: true, Status: "exited", Output: big, Cursor: 1})
	if len(d.Text()) > ShellOutputLimit {
		t.Fatalf("kept %d bytes", len(d.Text()))
	}
	if !strings.Contains(strings.Join(d.Render(60, 6), "\n"), OmittedLine) {
		t.Fatal("omitted line missing")
	}
}

func TestWorkspacesRemoveNeedsForceConfirmation(t *testing.T) {
	st := store.NewState()
	st.Sessions["s1"] = &store.SessionState{Meta: wire.SessionInfo{ID: "s1", ProjectID: "p1", Directory: "/w/two"}}
	d := NewWorkspaces(st, "s1")
	if em := d.Drain(); len(em.Effects) != 1 || em.Effects[0].Args["project_id"] != "p1" {
		t.Fatalf("%+v", em.Effects)
	}
	d.Update(WorktreesLoaded{Items: []WorktreeRow{{Directory: "/w/one", Branch: "one", Head: "abcdef123456"}, {Directory: "/w/two", Branch: "two"}}})
	out := strings.Join(d.Render(70, 10), "\n")
	if !strings.Contains(out, "one") || !strings.Contains(out, "abcdef12") || !strings.Contains(out, "/w/two") || !strings.Contains(out, "● two") {
		t.Fatalf("render:\n%s", out)
	}
	d.Key(press(t, KeyWorktreeRemove))
	if out := strings.Join(d.Render(70, 10), "\n"); !strings.Contains(out, "Remove the worktree /w/one?") {
		t.Fatalf("first confirmation:\n%s", out)
	}
	d.Key(typed("y"))
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffWorktreeRemove || em.Effects[0].Args["force"] != "" {
		t.Fatalf("first call %+v", em.Effects)
	}
	d.Update(WorktreeRemoved{Directory: "/w/one", Dirty: true, Changes: "M a.go"})
	if out := strings.Join(d.Render(70, 10), "\n"); !strings.Contains(out, "M a.go") || !strings.Contains(out, "anyway") {
		t.Fatalf("second confirmation:\n%s", out)
	}
	d.Key(typed("y"))
	em = d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Args["force"] != "1" {
		t.Fatalf("forced call %+v", em.Effects)
	}
	d.Update(WorktreeRemoved{Directory: "/w/one"})
	if got := d.Directories(); len(got) != 1 || got[0] != "/w/two" {
		t.Fatalf("after removal %v", got)
	}
}

func TestWorkspacesFailedRemoveKeepsList(t *testing.T) {
	d := NewWorkspaces(store.NewState(), "s1")
	d.Drain()
	d.Update(WorktreesLoaded{Items: []WorktreeRow{{Directory: "/w/one", Branch: "one"}}})
	d.Key(press(t, KeyWorktreeRemove))
	d.Key(typed("y"))
	d.Drain()
	d.Update(WorktreeRemoved{Directory: "/w/one", Err: "locked"})
	if got := d.Directories(); len(got) != 1 {
		t.Fatalf("list changed: %v", got)
	}
	d.Key(press(t, KeyWorktreeRemove))
	d.Key(typed("n"))
	if len(d.Drain().Effects) != 0 {
		t.Fatal("cancel must not call the Core")
	}
	res := d.Key(press(t, "enter"))
	if p, ok := res.Value.(WorkspacePicked); !ok || p.Directory != "/w/one" {
		t.Fatalf("%+v", res)
	}
}

func TestSkillPicker(t *testing.T) {
	d := NewSkillPicker(store.State{}, "")
	d.Drain()
	d.Update(SkillsLoaded{Skills: []SkillRow{
		{Name: "review", Description: "Review code\nsecond line", Scope: "project"},
		{Name: "deploy", Description: "Ship it", Scope: "plugin-x"},
	}})
	out := strings.Join(d.Render(70, 10), "\n")
	if !strings.Contains(out, "review") || !strings.Contains(out, "Review code") || strings.Contains(out, "second line") || !strings.Contains(out, "plugin-x") {
		t.Fatalf("render:\n%s", out)
	}
	typeInto(d, "ship") // the filter reaches the description
	if got := d.IDs(); len(got) != 1 || got[0] != "deploy" {
		t.Fatalf("filter %v", got)
	}
	c := d.Key(press(t, "enter")).Value.(SkillChosen)
	if c.Name != "deploy" || c.SessionID != "" || c.InsertText() != "/deploy " {
		t.Fatalf("%+v", c)
	}
}
