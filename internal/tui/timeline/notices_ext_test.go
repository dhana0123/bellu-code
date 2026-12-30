package timeline

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func tfNotice(id, source, state, session, agent, text string) *store.MessageState {
	m := &store.MessageState{Meta: wire.Message{ID: id, Role: "assistant", Agent: agent, TimeCreated: 5,
		Notice: &wire.Notice{Source: source, State: state, SessionID: session}}}
	if text != "" {
		m.Parts = []store.PartState{part(id+"p", "text", `{"text":"`+text+`"}`)}
	}
	return m
}

func noticeRows(rows []Row) []Row {
	var out []Row
	for _, r := range rows {
		if r.Kind == RowNotice {
			out = append(out, r)
		}
	}
	return out
}

func TestNoticeRowsByStateAndSource(t *testing.T) {
	prof := testProfile(t, false)
	cases := []struct {
		src, state, agent, text, want string
	}{
		{"subagent", "completed", "", "scan the repo", "↳ Subagent finished · scan the repo"},
		{"subagent", "completed", "explore", "found it", "↳ Explore finished · found it"},
		{"subagent", "error", "", "boom", "! Subagent failed · boom"},
		{"subagent", "cancelled", "", "", "! Subagent cancelled"},
		{"shell", "completed", "", "ls -la", "↳ Shell finished · ls -la"},
		{"codemode", "error", "", "x", "! Script failed · x"},
		{"goal", "", "", "ship it", "◎ ship it"},
		{"memory", "", "", "saved", "◈ saved"},
		{"memory", "", "", "", "◈ memory"},
	}
	for _, c := range cases {
		msgs := []*store.MessageState{tfUser("u", "", 1), tfNotice("n", c.src, c.state, "ses_child", c.agent, c.text)}
		rows := noticeRows(BuildRows(msgs, RowOpts{}))
		if len(rows) != 1 {
			t.Fatalf("%v: %d notice rows", c, len(rows))
		}
		in := rows[0].Ext.(NoticeInfo)
		got := tfPlain(RenderNotice(in, 80, prof, 1))
		if got != c.want {
			t.Errorf("%v: got %q want %q", c, got, c.want)
		}
	}
}

func TestNoticeTokens(t *testing.T) {
	prof := testProfile(t, false)
	pt := painter{p: prof}
	for state, tok := range map[string]theme.Token{"completed": "info", "error": "error", "cancelled": "warning"} {
		line := RenderNotice(NoticeInfo{Source: "subagent", State: state, Actor: "Subagent"}, 60, prof, 1)[0]
		verb, _, marker, _ := noticeVerb(state)
		want := pt.paint(style{tok: tok}, marker+" Subagent "+verb)
		if line != want {
			t.Errorf("%s: %q != %q", state, line, want)
		}
	}
}

func TestNoticeDescriptionIsCutToTheWidth(t *testing.T) {
	prof := testProfile(t, false)
	in := NoticeInfo{Source: "shell", State: "completed", Actor: "Shell", Text: strings.Repeat("word ", 40)}
	for w := 1; w <= 60; w++ {
		for _, l := range RenderNotice(in, w, prof, 1) {
			if render.Width(l) > w {
				t.Fatalf("width %d: %q", w, tfPlain([]string{l}))
			}
		}
	}
}

func TestNoticeReplacesTheRowsOfItsMessage(t *testing.T) {
	n := tfNotice("n", "subagent", "completed", "ses_c", "", "done")
	n.Parts = append(n.Parts, part("x", "notice", `{"text":"extra"}`))
	msgs := []*store.MessageState{tfUser("u", "", 1), n, tfText(tfAsst("a", "t", 6, 7, nil))}
	rows := BuildRows(msgs, RowOpts{})
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	// The notice message is no turn: only the assistant message gets a footer.
	if got := strings.Join(ids, ","); got != "u/up,n/notice,a/ap,a/turnfooter" {
		t.Fatalf("rows %s", got)
	}
}

func TestNoticeWithoutPartsGetsARow(t *testing.T) {
	msgs := []*store.MessageState{tfUser("u", "", 1), tfNotice("n", "goal", "", "", "", ""), tfText(tfAsst("a", "t", 6, 0, nil))}
	var ids []string
	for _, r := range BuildRows(msgs, RowOpts{}) {
		ids = append(ids, r.ID)
	}
	if got := strings.Join(ids, ","); got != "u/up,n/notice,a/ap" {
		t.Fatalf("rows %s", got)
	}
}

func TestNoticeTargetIsTheChildSessionOfSubagentRows(t *testing.T) {
	rows := noticeRows(BuildRows([]*store.MessageState{
		tfNotice("n1", "subagent", "completed", "ses_child", "", "x"),
		tfNotice("n2", "subagent", "completed", "", "", "x"),
		tfNotice("n3", "shell", "completed", "ses_other", "", "x"),
	}, RowOpts{}))
	if len(rows) != 3 {
		t.Fatal(len(rows))
	}
	if id, ok := NoticeTarget(rows[0]); !ok || id != "ses_child" {
		t.Fatalf("subagent: %q %v", id, ok)
	}
	for _, r := range rows[1:] {
		if _, ok := NoticeTarget(r); ok {
			t.Fatalf("%s must not open a session", r.ID)
		}
	}
	if _, ok := NoticeTarget(Row{Kind: RowUser}); ok {
		t.Fatal("user row")
	}
}

func TestNoticeRowVersionFollowsContent(t *testing.T) {
	a := noticeRows(BuildRows([]*store.MessageState{tfNotice("n", "subagent", "completed", "s", "", "a")}, RowOpts{}))[0]
	b := noticeRows(BuildRows([]*store.MessageState{tfNotice("n", "subagent", "error", "s", "", "a")}, RowOpts{}))[0]
	if a.ID != b.ID || a.Version == b.Version {
		t.Fatalf("versions %d %d", a.Version, b.Version)
	}
}

func TestRegisteredRenderersAreWired(t *testing.T) {
	prof := testProfile(t, true)
	rows := BuildRows([]*store.MessageState{tfUser("u", "", 1), tfText(tfAsst("a", "t", 2, 2000, nil)), tfNotice("n", "goal", "", "", "", "go")}, RowOpts{})
	got := 0
	for _, r := range rows {
		if r.Kind != RowTurnFooter && r.Kind != RowNotice {
			continue
		}
		lines, ok := RenderRegistered(r, RowRenderCtx{Width: 50, Profile: prof})
		if !ok || len(lines) == 0 {
			t.Fatalf("%s has no renderer", r.Kind)
		}
		got++
	}
	if got != 2 {
		t.Fatalf("got %d special rows", got)
	}
}
