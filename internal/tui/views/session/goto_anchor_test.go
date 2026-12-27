package session

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

var sgrRE = regexp.MustCompile(`38;2;\d+;\d+;\d+`)

func toolMsg(id, session string, seq int64, tool, status string, input, extra map[string]any) wire.MessageWithParts {
	d := map[string]any{"tool": tool, "status": status, "input": input}
	for k, v := range extra {
		d[k] = v
	}
	data, _ := json.Marshal(d)
	return wire.MessageWithParts{
		Message: wire.Message{ID: id, SessionID: session, Seq: seq, Role: "assistant", TurnID: "t" + id, TimeCreated: 1700000000000 + seq},
		Parts:   []wire.Part{{ID: id + "-p", MessageID: id, SessionID: session, Type: "tool", CallID: "call-" + id, Data: data}},
	}
}

func TestJumpToLastUserMessage(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	r.chord(tea.KeyEnd, tea.ModAlt)
	rows := r.rows()
	if !strings.Contains(strings.Join(rows, "\n"), "line 59") {
		t.Fatalf("last user message not visible:\n%s", r.screen())
	}
	// With no user message the Timeline does not move.
	e := newRig(t, 100, 20, textMsg("m2", "s1", "assistant", 2, "only the assistant"))
	before := e.v.per["s1"].scroll
	e.chord(tea.KeyEnd, tea.ModAlt)
	if after := e.v.per["s1"].scroll; after != before {
		t.Fatalf("scroll moved without a user message: %+v -> %+v", before, after)
	}
}

func TestGoToErrorExpandsTheGroupAndScrolls(t *testing.T) {
	msgs := []wire.MessageWithParts{
		textMsg("m1", "s1", "user", 1, "start"),
		toolMsg("m2", "s1", 2, "read", "error", map[string]any{"path": "/x/y.go"}, map[string]any{"error": "boom happened"}),
	}
	msgs = append(msgs, manyLines(70)[2:]...)
	for i := range msgs[2:] {
		msgs[2+i].Message.ID = "z" + itoa(i)
		msgs[2+i].Message.Seq = int64(10 + i)
		msgs[2+i].Parts[0].MessageID = "z" + itoa(i)
		msgs[2+i].Parts[0].ID = "zp" + itoa(i)
	}
	r := newRig(t, 100, 20, msgs...)
	r.run(keys.ActGoToError)
	s := r.v.per["s1"]
	i, ok := timeline.FindAnchor(s.rows, "m2/m2-p")
	if !ok || s.rows[i].Kind != timeline.RowToolGroup {
		t.Fatalf("fixture: %v %v", ok, i)
	}
	if !timeline.IsExpanded(s.expand, s.rows[i]) {
		t.Fatal("the group that holds the error stayed collapsed")
	}
	r.want(t, "boom happened")
	// Without any error the action says so and does not move.
	e := newRig(t, 100, 20, manyLines(4)...)
	e.run(keys.ActGoToError)
	e.want(t, NoErrorToGo)
}

func TestMissingAnchorShowsToastAndKeepsScroll(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	s := r.v.per["s1"]
	before := s.scroll
	if r.v.goToAnchor(s, "nope/none") {
		t.Fatal("went to a missing anchor")
	}
	if s.scroll != before {
		t.Fatal("scroll moved")
	}
	out := r.v.goToAnchorOutcome(app.Env{Now: time.Now()}, s, "nope/none")
	if len(out.Msgs) != 1 {
		t.Fatalf("msgs %v", out.Msgs)
	}
	if ts, ok := out.Msgs[0].(store.ToastShown); !ok || ts.Text != "Message not found" || ts.Level != store.ToastInfo {
		t.Fatalf("toast %+v", out.Msgs[0])
	}
}

func TestPendingAnchorAppliesWhenRowsAppear(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	r.v.GoToAnchor("s1", "m3/m3-p")
	r.h.Send(store.ToastExpired{ID: 999}) // any redraw
	s := r.v.per["s1"]
	r.screen()
	if s.jumpAnchor != "" {
		t.Fatalf("pending anchor not applied: %q", s.jumpAnchor)
	}
	if !strings.Contains(r.rows()[1], "line 3") {
		t.Fatalf("anchor row not first: %q", r.rows()[1])
	}
}

func TestMarkdownSourceToggleShowsSourceAndSaves(t *testing.T) {
	r := newRig(t, 100, 20, textMsg("m1", "s1", "user", 1, "hi"), textMsg("m2", "s1", "assistant", 2, "**bold** word"))
	r.want(t, "bold word")
	r.wantNot(t, "**bold**")
	r.run(keys.ActToggleMarkdownSource)
	if !r.h.State().Prefs.Bool(prefs.KeyMarkdownSource) {
		t.Fatal("the preference did not switch on")
	}
	r.want(t, "**bold** word")
	r.run(keys.ActToggleMarkdownSource)
	r.want(t, "bold word")
	r.wantNot(t, "**bold**")
}

func TestReasoningIsOneMutedStyle(t *testing.T) {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	p := theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
	weak, _ := th.Color(theme.Dark, "text-weak")
	src := "# Plan\n\nuse **bold** and `code`\n"
	lines := reasoningLines(src, 60, true, false, p)
	joined := strings.Join(lines, "\n")
	for _, m := range sgrRE.FindAllString(joined, -1) {
		if m != "38;2;"+itoa(int(weak.R))+";"+itoa(int(weak.G))+";"+itoa(int(weak.B)) {
			t.Errorf("reasoning has color %s besides text-weak", m)
		}
	}
	if !strings.Contains(stripANSI(joined), "▾ Thinking") || !strings.Contains(joined, "\x1b[1;") {
		t.Errorf("header or bold lost: %q", joined)
	}
	collapsed := reasoningLines(src, 60, false, false, p)
	if len(collapsed) != 1 || !strings.Contains(stripANSI(collapsed[0]), "▸ Thinking: # Plan") {
		t.Errorf("collapsed %q", collapsed)
	}
	// Source mode keeps the characters of the text.
	srcLines := reasoningLines(src, 60, true, true, p)
	if got := stripANSI(strings.Join(srcLines, "\n")); !strings.Contains(got, "use **bold** and `code`") {
		t.Errorf("source mode changed the text: %q", got)
	}
}

func subagentSessions() (store.State, *store.SessionState) {
	data, _ := json.Marshal(map[string]any{"tool": "subagent", "status": "completed",
		"input": map[string]any{"description": "dig"}, "metadata": map[string]any{"session_id": "child"}})
	parent := &store.SessionState{
		Order: []string{"pm1"},
		Messages: map[string]*store.MessageState{"pm1": {
			Meta:  wire.Message{ID: "pm1", Role: "assistant"},
			Parts: []store.PartState{{Part: wire.Part{ID: "pp1", MessageID: "pm1", Type: "tool", Data: data}}},
		}},
	}
	st := store.NewState()
	st.Sessions = map[string]*store.SessionState{
		"parent": parent,
		"child":  {Meta: wire.SessionInfo{ID: "child", ParentID: "parent"}},
	}
	return st, parent
}

func TestBackToParentOpensParentAtSubagentRow(t *testing.T) {
	st, parent := subagentSessions()
	if got := SubagentAnchor(parent, "child"); got != "pm1/pp1" {
		t.Fatalf("anchor %q", got)
	}
	if SubagentAnchor(parent, "other") != "" || SubagentAnchor(nil, "child") != "" {
		t.Fatal("anchor for a session that is not a child")
	}
	v := New(Deps{Profile: theme.Profile{NoColor: true}})
	env := app.Env{State: st, Composer: composer.NewBuffer(), Now: time.Now()}
	out := v.backToParent(env, "child")
	nav, ok := out.Msgs[0].(store.Navigate)
	if !ok || nav.Route.SessionID != "parent" {
		t.Fatalf("msgs %+v", out.Msgs)
	}
	if v.per["parent"] == nil || v.per["parent"].jumpAnchor != "pm1/pp1" {
		t.Fatal("the parent is not set to go to the subagent row")
	}
	// A session without a parent says so.
	out = v.backToParent(env, "parent")
	if ts, ok := out.Msgs[0].(store.ToastShown); !ok || ts.Text != NoParent {
		t.Fatalf("msgs %+v", out.Msgs)
	}
}

func TestShellOutputOpensTheDialogForABackgroundCommand(t *testing.T) {
	msgs := []wire.MessageWithParts{
		textMsg("m1", "s1", "user", 1, "run it"),
		toolMsg("m2", "s1", 2, "bash", "completed", map[string]any{"command": "npm run dev"}, map[string]any{"metadata": map[string]any{"shellID": "sh_1"}}),
		toolMsg("m3", "s1", 3, "bash", "completed", map[string]any{"command": "ls"}, nil),
	}
	r := newRig(t, 100, 24, msgs...)
	r.run(keys.ActShellOutput)
	st := r.h.State()
	if len(st.Dialogs) == 0 || st.Dialogs[len(st.Dialogs)-1].Kind != dialogs.KindShellOutput {
		t.Fatalf("dialogs %+v", st.Dialogs)
	}
	d := st.Dialogs[len(st.Dialogs)-1]
	if d.Args["id"] != "sh_1" || d.Args["command"] != "npm run dev" {
		t.Fatalf("args %+v", d.Args)
	}
	r.want(t, "Shell output")
	// A session whose shell commands have no record says so.
	e := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "x"), msgs[2])
	e.run(keys.ActShellOutput)
	e.want(t, "No shell record")
}
