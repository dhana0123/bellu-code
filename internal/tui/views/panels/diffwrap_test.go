package panels

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

const (
	wrapHead = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	wrapTail = "0123456789tailmarker"
)

// squeeze joins the words of a screen, so a line wrapped over several rows reads as one.
func squeeze(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(dvANSI.ReplaceAllString(s, ""), "│", " ")), "")
}

func wrapFiles() []wire.FileChange {
	return []wire.FileChange{{Path: "a.go", Status: "modified", Additions: 1, Deletions: 1,
		Patch: "--- a/a.go\n+++ b/a.go\n@@ -1,1 +1,1 @@\n-short\n+" + wrapHead + wrapTail + "\n"}}
}

// A Changes panel wraps a long diff line when diff_wrap is on and cuts it when off (Requirement 21.123).
func TestChangesDiffWrapOnContinuesLongLines(t *testing.T) {
	for _, wrap := range []bool{true, false} {
		p := NewChanges("s1", plain)
		p.SetDiffWrap(wrap)
		answer(t, p, wrapFiles())
		p.Key(ck("enter"))
		s := screenOf(p, 40, 14)
		has := squeeze(s) != "" && strings.Contains(squeeze(s), wrapHead+wrapTail)
		if wrap && !has {
			t.Fatalf("wrap on lost the end of the line:\n%s", s)
		}
		if !wrap && (has || !strings.Contains(s, render.Ellipsis)) {
			t.Fatalf("wrap off must cut the line with an ellipsis:\n%s", s)
		}
	}
}

func prefsWithWrap(on bool) prefs.Prefs {
	p := prefs.Default()
	p.Ext = map[string]any{"diff_wrap": on}
	return p
}

// The Diff_Viewer follows the diff_wrap preference of the state on every render.
func TestDiffViewerDiffWrapFollowsPreference(t *testing.T) {
	v, env := dvOpen(t)
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceSession, Req: v.req, Files: wrapFiles()})
	env.State.Prefs = prefsWithWrap(true)
	on := dvText(v.Render(env, 70, 20))
	if !strings.Contains(squeeze(on), wrapHead+wrapTail) {
		t.Fatalf("wrap on lost the end of the line:\n%s", on)
	}
	env.State.Prefs = prefsWithWrap(false)
	off := dvText(v.Render(env, 70, 20))
	if strings.Contains(squeeze(off), wrapTail) || !strings.Contains(off, render.Ellipsis) {
		t.Fatalf("wrap off must cut the line:\n%s", off)
	}
	env.State.Prefs = prefsWithWrap(true)
	if again := dvText(v.Render(env, 70, 20)); !strings.Contains(squeeze(again), wrapHead+wrapTail) {
		t.Fatalf("turning wrap on again did not rebuild the rows:\n%s", again)
	}
}

// Hunk jumps still land on hunk headers when wrapping moves the rows.
func TestDiffViewerHunkJumpAfterWrappedLines(t *testing.T) {
	long := strings.Repeat("x", 120)
	patch := "@@ -1,1 +1,1 @@\n-" + long + "\n+" + long + "y\n@@ -20,1 +20,1 @@\n-a\n+b\n"
	v, env := dvOpen(t)
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceSession, Req: v.req, Files: []wire.FileChange{{Path: "w.go", Status: "modified", Patch: patch}}})
	env.State.Prefs = prefsWithWrap(true)
	rows := v.Render(env, 70, 30)
	press(v, env, "n")
	if !strings.Contains(dvText(v.Render(env, 70, 30)), "@@ -20,1 +20,1 @@") || len(rows) == 0 {
		t.Fatal("second hunk header is not visible after jumping to it")
	}
}
