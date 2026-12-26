package keys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSeq(t *testing.T) {
	good := []string{"ctrl+x", "alt+b", "shift+tab", "esc", "pgup", "f5", "<leader>n", "<leader>M", "ctrl+shift+c", "<leader>/"}
	for _, s := range good {
		q, err := ParseSeq(s)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		if q.String() != s {
			t.Errorf("%q round-trips to %q", s, q.String())
		}
	}
	for _, s := range []string{"", "ctrl+", "hyper+x", "ctrl+ctrl+x", "f13", "<leader>", "foo"} {
		if _, err := ParseSeq(s); err == nil {
			t.Errorf("%q parsed, want error", s)
		}
	}
}

func TestDefaultsOneDefaultPerRequiredAction(t *testing.T) {
	required := []Action{ActHome, ActSidebar, ActSearch, ActSessionNew, ActSessionList, ActModelList,
		ActAgentNext, ActThemeList, ActStatus, ActHelp, ActUndo, ActRedo, ActCompact, ActInterrupt,
		ActExit, ActEditor, ActCopy, ActPageUp, ActPageDown, ActLeader, ActPalette}
	count := map[Action]int{}
	for _, b := range Defaults() {
		if b.Fallback {
			continue
		}
		if len(b.Seqs) != 1 {
			t.Errorf("%s has %d default sequences", b.Action, len(b.Seqs))
		}
		count[b.Action]++
	}
	for _, a := range Registry() {
		if count[a.Action] != 1 {
			t.Errorf("%s has %d primary bindings", a.Action, count[a.Action])
		}
	}
	for _, a := range required {
		if count[a] != 1 {
			t.Errorf("required %s missing default", a)
		}
	}
	if got := mustSeq("ctrl+x"); !Defaults()[0].Seqs[0].Equal(got) {
		t.Errorf("leader default is not ctrl+x")
	}
}

func TestDefaultsHaveNoConflicts(t *testing.T) {
	_, diags := Resolve(Defaults(), nil)
	if len(diags) != 0 {
		t.Fatalf("diagnostics: %v", diags)
	}
}

func TestResolveOverride(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{ActPalette: {"alt+p"}})
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	if r.Display(ActPalette) != "alt+p" {
		t.Errorf("got %q", r.Display(ActPalette))
	}
	if a, ok := r.Lookup(CtxSession, mustSeq("alt+p")); !ok || a != ActPalette {
		t.Errorf("lookup %v %v", a, ok)
	}
	if _, ok := r.Lookup(CtxSession, mustSeq("ctrl+p")); ok {
		t.Error("old default still bound")
	}
}

func TestResolveInvalidKeepsDefault(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{
		ActPalette:    {"ctrl+"},
		"no.such":     {"ctrl+q"},
		ActSessionNew: {"<leader>z"},
	})
	if len(diags) != 2 || diags[0].Kind != Invalid || diags[1].Kind != Invalid {
		t.Fatalf("diags: %v", diags)
	}
	if r.Display(ActPalette) != "ctrl+p" {
		t.Errorf("default lost: %q", r.Display(ActPalette))
	}
	if r.Display(ActSessionNew) != "<leader>z" {
		t.Errorf("valid override ignored")
	}
}

func TestResolveConflictLaterKeepsDefault(t *testing.T) {
	// session.new (earlier) is moved to ctrl+h; app.help (later) is moved onto the same key.
	r, diags := Resolve(Defaults(), map[Action][]string{
		ActSessionNew: {"ctrl+h"},
		ActHelp:       {"ctrl+h"},
	})
	if len(diags) != 1 {
		t.Fatalf("diags: %v", diags)
	}
	d := diags[0]
	if d.Kind != Conflict || d.A != ActSessionNew || d.B != ActHelp || d.Key != "ctrl+h" {
		t.Errorf("diag: %+v", d)
	}
	if r.Display(ActHelp) != "<leader>h" || r.Display(ActSessionNew) != "ctrl+h" {
		t.Errorf("help=%q new=%q", r.Display(ActHelp), r.Display(ActSessionNew))
	}
}

func TestResolveConflictWithLaterDefault(t *testing.T) {
	// Earlier action takes a key that a later action holds by default.
	r, diags := Resolve(Defaults(), map[Action][]string{ActPalette: {"<leader>h"}})
	if len(diags) != 1 || diags[0].Kind != Conflict || diags[0].A != ActPalette || diags[0].B != ActHelp {
		t.Fatalf("diags: %v", diags)
	}
	if r.Display(ActHelp) != "<leader>h" {
		t.Errorf("later action lost default")
	}
	if a, _ := r.Lookup(CtxGlobal, mustSeq("<leader>h")); a != ActHelp {
		t.Errorf("lookup=%s", a)
	}
}

func TestSameKeyDifferentContextIsNotConflict(t *testing.T) {
	_, diags := Resolve(Defaults(), nil)
	if len(diags) != 0 { // esc is bound for interrupt (session) and cancel (dialog)
		t.Fatal(diags)
	}
}

// Web shortcut table in shortcuts.ts: Mod is Ctrl on non-mac platforms.
// Each row names the chords in that file for an action.
var webTable = []struct {
	action Action
	chords []string
	source []string // fragments that must still appear in shortcuts.ts
}{
	{ActHome, []string{"ctrl+b"}, []string{`key === "b"`, `: "home"`}},
	{ActSidebar, []string{"ctrl+shift+b"}, []string{`key === "b"`, `"sidebar"`}},
	{ActSearch, []string{"ctrl+shift+f", "ctrl+k"}, []string{`key === "f" && e.shiftKey`, `key === "k" && !e.shiftKey`, `"search"`}},
}

// Differences between the TUI default and the web chords. A terminal cannot
// reliably report ctrl+shift+letter, and ctrl+b / ctrl+k collide with common
// terminal and editor use, so these three use leader sequences (design,
// Keys package).
var documentedDiffs = map[Action]string{
	ActHome:    "<leader>g",
	ActSidebar: "<leader>b",
	ActSearch:  "<leader>/",
}

func TestWebShortcutTableComparison(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "packages", "app", "src", "shell", "logic", "shortcuts.ts"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	for _, row := range webTable {
		for _, frag := range row.source {
			if !strings.Contains(text, frag) {
				t.Errorf("shortcuts.ts no longer contains %q for %s; update webTable", frag, row.action)
			}
		}
	}
	// Every action returned by the web file must be in the table.
	for _, a := range []string{`"home"`, `"sidebar"`, `"search"`} {
		if !strings.Contains(text, a) {
			t.Errorf("shortcuts.ts lacks %s", a)
		}
	}
	if n := strings.Count(text, `if (key === "`); n != 3 {
		t.Errorf("shortcuts.ts has %d shortcut branches, table expects 3", n)
	}

	r, _ := Resolve(Defaults(), nil)
	for _, row := range webTable {
		got := r.Display(row.action)
		same := false
		for _, c := range row.chords {
			if c == got {
				same = true
			}
		}
		want, listed := documentedDiffs[row.action]
		switch {
		case same && listed:
			t.Errorf("%s matches the web chord but is listed as a difference", row.action)
		case !same && !listed:
			t.Errorf("%s: TUI %q differs from web %v and is not listed", row.action, got, row.chords)
		case !same && got != want:
			t.Errorf("%s: TUI %q, listed difference says %q", row.action, got, want)
		}
	}
}
