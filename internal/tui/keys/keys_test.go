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

func TestDefaultsChordLists(t *testing.T) {
	bound := []Action{ActSidebar, ActSessionNew, ActSessionList, ActModelList, ActAgentNext, ActStatus,
		ActUndo, ActRedo, ActCompact, ActInterrupt, ActExit, ActEditor, ActCopy, ActPageUp, ActPageDown,
		ActLeader, ActPalette}
	empty := []Action{ActHome, ActSearch, ActThemeList, ActHelp, ActToggleThink, ActToggleTools, ActToggleStamps,
		ActAgentPrev, ActGoSettings, ActPanelFiles}
	n := map[Action]int{}
	seqs := map[Action]int{}
	for _, b := range Defaults() {
		n[b.Action]++
		seqs[b.Action] += len(b.Seqs)
	}
	for _, a := range Registry() {
		if n[a.Action] < 1 {
			t.Errorf("%s has no binding, so a user chord could not apply (Requirement 3.3)", a.Action)
		}
	}
	for _, a := range bound {
		if seqs[a] < 1 {
			t.Errorf("%s has no default chord", a)
		}
	}
	for _, a := range empty {
		if seqs[a] != 0 {
			t.Errorf("%s has %d default chords, want none (Requirement 3.2)", a, seqs[a])
		}
	}
	if seqs[ActPalette] != 3 || seqs[ActExit] != 3 || seqs[ActNewline] != 4 {
		t.Errorf("chord counts palette=%d exit=%d newline=%d, want 3 3 4", seqs[ActPalette], seqs[ActExit], seqs[ActNewline])
	}
	if got := mustSeq("ctrl+x"); !Defaults()[0].Seqs[0].Equal(got) {
		t.Errorf("leader default is not ctrl+x")
	}
}
func TestEverySeveralChordsRunTheAction(t *testing.T) {
	r, _ := Resolve(Defaults(), nil)
	for _, k := range []string{"ctrl+p", "ctrl+shift+p", "super+k"} {
		if a, ok := r.Lookup(CtxGlobal, mustSeq(k)); !ok || a != ActPalette {
			t.Errorf("%s -> %v %v, want the palette", k, a, ok)
		}
	}
	if got := r.Keys(ActPalette); len(got) != 3 {
		t.Errorf("Keys = %v", got)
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
	for _, k := range []string{"ctrl+shift+p", "super+k"} {
		if a, ok := r.Lookup(CtxGlobal, mustSeq(k)); ok {
			t.Errorf("old default %s still bound to %s", k, a)
		}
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
	if r.Display(ActPalette) != "ctrl+p" || len(r.Keys(ActPalette)) != 3 {
		t.Errorf("default lost: %q", r.Keys(ActPalette))
	}
	if r.Display(ActSessionNew) != "<leader>z" {
		t.Errorf("valid override ignored")
	}
}

func TestResolveConflictLaterKeepsDefault(t *testing.T) {
	// session.new (earlier) is moved to ctrl+h; app.status (later) is moved onto the same key.
	r, diags := Resolve(Defaults(), map[Action][]string{
		ActSessionNew: {"ctrl+h"},
		ActStatus:     {"ctrl+h"},
	})
	if len(diags) != 1 {
		t.Fatalf("diags: %v", diags)
	}
	d := diags[0]
	if d.Kind != Conflict || d.A != ActSessionNew || d.B != ActStatus || d.Key != "ctrl+h" {
		t.Errorf("diag: %+v", d)
	}
	if r.Display(ActStatus) != "<leader>s" || r.Display(ActSessionNew) != "ctrl+h" {
		t.Errorf("status=%q new=%q", r.Display(ActStatus), r.Display(ActSessionNew))
	}
}

func TestResolveUserBindingBeatsDefaultOfAnotherAction(t *testing.T) {
	// Requirement 3.9: a user binding keeps a chord that is a default of another
	// action; the default is unbound and the conflict is reported.
	for name, user := range map[string]map[Action][]string{
		"user action earlier": {ActPalette: {"<leader>s"}},
		"user action later":   {ActSubmit: {"<leader>s"}, ActInterrupt: {"<leader>s"}},
	} {
		r, diags := Resolve(Defaults(), user)
		if len(diags) == 0 || diags[0].Kind != Conflict || !diags[0].UserBinding || diags[0].B != ActStatus {
			t.Fatalf("%s: diags: %v", name, diags)
		}
		if got := r.Keys(ActStatus); len(got) != 0 {
			t.Errorf("%s: status still holds %v", name, got)
		}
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
	ActHome:    "",
	ActSidebar: "<leader>b",
	ActSearch:  "",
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
