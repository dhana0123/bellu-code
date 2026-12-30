package session

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func manyLines(n int) []wire.MessageWithParts {
	var msgs []wire.MessageWithParts
	for i := 1; i <= n; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		msgs = append(msgs, textMsg("m"+itoa(i), "s1", role, int64(i), "line "+itoa(i)))
	}
	return msgs
}

func (r *rig) rows() []string { return termtest.New(r.h, r.w, r.ht).Grid().Rows() }

func (r *rig) chord(code rune, mod tea.KeyMod) { r.h.Send(tea.KeyPressMsg{Code: code, Mod: mod}) }

func TestFindBarCountsStepsWrapsAndCloses(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	r.leader('f')
	r.want(t, "Find:")
	r.typ("line 5")
	// line 5 and line 50..59.
	r.want(t, "1/11", "line 5")
	r.wantNot(t, "line 60")
	r.enter()
	r.want(t, "2/11")
	r.chord(tea.KeyEnter, tea.ModShift)
	r.chord(tea.KeyEnter, tea.ModShift)
	r.want(t, "11/11") // wrapped from the first match to the last
	r.chord(tea.KeyEnter, tea.ModShift)
	r.chord(tea.KeyEnter, tea.ModShift)
	r.want(t, "9/11")
	before := r.v.per["s1"].scroll
	r.esc()
	r.wantNot(t, "Find:", "/11")
	if after := r.v.per["s1"].scroll; after != before {
		t.Fatalf("esc moved the Timeline: %+v -> %+v", before, after)
	}
}

func TestFindBarNoMatchKeepsScroll(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	before := r.screen()
	r.leader('f')
	r.typ("zzz")
	r.want(t, NoMatches)
	r.esc()
	if got := r.screen(); got != before {
		t.Fatalf("screen changed:\n%s\n---\n%s", before, got)
	}
}

func TestFindBarTypingKeysDoNotReachComposer(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(4)...)
	r.leader('f')
	r.typ("line")
	r.esc()
	r.want(t, "Send a follow-up")
}

func TestHighlightLineMarksCurrentMatchDistinctly(t *testing.T) {
	prof := theme.Profile{NoColor: true}
	got := highlightLine(prof, "\x1b[1mab AB ab\x1b[0m", "ab", 1)
	if plain := stripANSI(got); !strings.Contains(plain, "ab") {
		t.Fatalf("text lost: %q", plain)
	}
	sel, _ := theme.Attrs(theme.RoleSelection)
	foc, _ := theme.Attrs(theme.RoleFocus)
	_ = sel
	_ = foc
	if strings.Count(got, "\x1b[7m") < 3 { // two selections (reverse) and the extra reverse of the current one
		t.Fatalf("matches not marked: %q", got)
	}
	if highlightLine(prof, "nothing here", "ab", 0) != "nothing here" {
		t.Fatal("line without match changed")
	}
	if highlightLine(prof, "x", "", 0) != "x" {
		t.Fatal("empty query changed the line")
	}
}

func TestNextAndPreviousUserMessage(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyHome})
	if !strings.Contains(r.rows()[3], "line 1") {
		t.Fatalf("top: %q", r.rows()[3])
	}
	r.chord(']', tea.ModSuper|tea.ModAlt)
	if got := r.rows()[3]; !strings.Contains(got, "line 3") || !strings.Contains(got, "▌") {
		t.Fatalf("next user message at top: %q", got)
	}
	r.chord('[', tea.ModSuper|tea.ModAlt)
	if got := r.rows()[3]; !strings.Contains(got, "line 1") {
		t.Fatalf("previous user message at top: %q", got)
	}
	r.chord('[', tea.ModSuper|tea.ModAlt) // none before: unchanged
	if got := r.rows()[3]; !strings.Contains(got, "line 1") {
		t.Fatalf("no previous user message moved the Timeline: %q", got)
	}
}

func TestLineScrollMovesOneRow(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyHome})
	// The user message has a blank line under it: one line down shows that
	// blank line at the top, a second one the reply.
	r.chord('e', tea.ModCtrl|tea.ModAlt)
	if got := r.rows()[3]; strings.Contains(got, "line 1") {
		t.Fatalf("line down: %q", got)
	}
	r.chord('e', tea.ModCtrl|tea.ModAlt)
	if got := r.rows()[3]; !strings.Contains(got, "line 2") {
		t.Fatalf("line down: %q", got)
	}
	r.chord('y', tea.ModCtrl|tea.ModAlt)
	r.chord('y', tea.ModCtrl|tea.ModAlt)
	if got := r.rows()[3]; !strings.Contains(got, "line 1") {
		t.Fatalf("line up: %q", got)
	}
	r.chord('y', tea.ModCtrl|tea.ModAlt) // already at the top
	if got := r.rows()[3]; !strings.Contains(got, "line 1") {
		t.Fatalf("clamp: %q", got)
	}
}

func TestThinkingModeCycle(t *testing.T) {
	msg := textMsg("m1", "s1", "assistant", 1, "answer")
	msg.Parts = append([]wire.Part{{ID: "r1", MessageID: "m1", SessionID: "s1", Type: "reasoning",
		Data: json.RawMessage(`{"text":"first thought\nsecond thought"}`)}}, msg.Parts...)
	r := newRig(t, 100, 24, textMsg("m0", "s1", "user", 0, "q"), msg)
	r.want(t, "▸ Thinking: first thought")
	r.wantNot(t, "second thought")
	r.run(keys.ActToggleThink) // collapsed -> hidden
	r.wantNot(t, "▸ Thinking", "▾ Thinking", "first thought")
	r.want(t, "answer", "Thinking: hidden")
	r.run(keys.ActToggleThink) // hidden -> shown
	r.want(t, "▾ Thinking", "second thought")
	r.run(keys.ActToggleThink) // shown -> collapsed
	r.want(t, "▸ Thinking: first thought")
	r.wantNot(t, "second thought")
}

func TestCopySessionIDAndTranscript(t *testing.T) {
	var copied []string
	old := Copy
	Copy = func(s string) error { copied = append(copied, s); return nil }
	defer func() { Copy = old }()
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"), textMsg("m2", "s1", "assistant", 2, "hi there"))
	r.run(keys.ActCopySessionID)
	r.want(t, "Copied session id")
	r.run(keys.ActCopyTranscript)
	r.want(t, "Copied transcript")
	if len(copied) != 2 || copied[0] != "s1" || copied[1] != "user:\nhello\n\nassistant:\nhi there" {
		t.Fatalf("copied %q", copied)
	}
}

func longEdit() wire.MessageWithParts {
	var nl []string
	for i := 0; i < 20; i++ {
		nl = append(nl, "newline"+itoa(i))
	}
	data, _ := json.Marshal(map[string]any{"tool": "edit", "status": "running",
		"input": map[string]string{"filePath": "a.go", "oldString": "old", "newString": strings.Join(nl, "\n")}})
	msg := textMsg("m1", "s1", "assistant", 1, "editing")
	msg.Parts = append(msg.Parts, wire.Part{ID: "t1", MessageID: "m1", SessionID: "s1", Type: "tool", CallID: "c1", Data: data})
	return msg
}

func TestPermissionFullscreenToggle(t *testing.T) {
	r := newRig(t, 100, 40, longEdit())
	r.h.Send(store.PermissionRequested{Data: wire.PermissionRequest{ID: "perm1", SessionID: "s1", Tool: "edit", Target: "a.go"}})
	r.want(t, "Permission required")
	r.wantNot(t, "newline19")
	r.chord('f', tea.ModCtrl)
	r.want(t, "newline19", "Allow once", "Deny")
	r.wantNot(t, "Work ·") // the header is gone: the prompt owns the area
	r.chord('f', tea.ModCtrl)
	r.want(t, "Permission required", "Work")
	r.wantNot(t, "newline19")
	// Answering the prompt leaves fullscreen.
	r.chord('f', tea.ModCtrl)
	r.want(t, "newline19")
	r.h.Send(store.PermissionReplied{Data: wire.PermissionRepliedData{ID: "perm1", SessionID: "s1", Reply: "allow-once"}})
	r.want(t, "Work")
	r.wantNot(t, "Permission required")
}

func TestComposerEditActions(t *testing.T) {
	r := newRig(t, 100, 20, textMsg("m1", "s1", "user", 1, "hello"))
	r.typ("zzqq")
	r.want(t, "│ zzqq")
	r.chord('u', tea.ModCtrl) // kill to line start
	r.wantNot(t, "zzqq")
	r.chord('y', tea.ModAlt) // yank
	r.want(t, "│ zzqq")
	r.chord('u', tea.ModCtrl)
	r.chord('-', tea.ModCtrl) // undo
	r.want(t, "│ zzqq")
	r.chord('.', tea.ModCtrl) // redo
	r.wantNot(t, "zzqq")
	r.typ("abc")
	r.chord('a', tea.ModSuper) // select all
	r.typ("X")
	r.want(t, "│ X")
	r.wantNot(t, "abc")
}

func TestJumpToMessageScrollsTimeline(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	r.rows()
	r.h.Send(app.JumpToMessage{SessionID: "s1", MessageID: "m31"})
	r.want(t, "line 31")
	r.wantNot(t, "line 60")
	// A message of another session is ignored.
	before := r.v.per["s1"].scroll
	r.h.Send(app.JumpToMessage{SessionID: "other", MessageID: "m1"})
	if r.v.per["s1"].scroll != before {
		t.Fatal("jump for another session moved the Timeline")
	}
}

func TestEveryViewActionIsHandledBySessionView(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(4)...)
	res, _ := keys.Resolve(keys.Defaults(), nil)
	env := app.Env{State: r.h.State(), Keys: res, Composer: r.h.Model().Composer(), Input: r.h.Model().Input()}
	for _, a := range app.ViewActions {
		switch a {
		case keys.ActAutocompleteComplete, keys.ActAutocompletePrev, keys.ActAutocompleteNext:
			continue // not handled while no suggestions show: the root falls back (see app.sharedChord)
		}
		if _, ok := r.v.Action(env, a); !ok {
			t.Errorf("session view does not handle %s", a)
		}
	}
}
