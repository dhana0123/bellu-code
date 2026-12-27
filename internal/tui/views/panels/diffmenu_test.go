package panels

import (
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

func labels(items []MenuItem) string {
	var out []string
	for _, it := range items {
		out = append(out, it.Label)
	}
	return strings.Join(out, "|")
}

func TestMenuItemsFollowMarkAndLocal(t *testing.T) {
	cases := []struct {
		marked, local bool
		want          string
	}{
		{false, false, "Mark reviewed|Copy path"},
		{true, false, "Mark not reviewed|Copy path"},
		{false, true, "Mark reviewed|Copy path|Open file"},
		{true, true, "Mark not reviewed|Copy path|Open file"},
	}
	for _, c := range cases {
		if got := labels(MenuItems("a.go", c.marked, c.local)); got != c.want {
			t.Errorf("marked=%v local=%v: %q, want %q", c.marked, c.local, got, c.want)
		}
	}
	if MenuItems("", true, true) != nil {
		t.Error("a menu without a file has entries")
	}
}

func TestPropClampMenuStaysOnScreen(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		w := rapid.IntRange(20, 200).Draw(t, "w")
		h := rapid.IntRange(8, 60).Draw(t, "h")
		mw := rapid.IntRange(4, 20).Draw(t, "mw")
		mh := rapid.IntRange(3, 6).Draw(t, "mh")
		x := rapid.IntRange(-5, w+20).Draw(t, "x")
		y := rapid.IntRange(-5, h+20).Draw(t, "y")
		cx, cy := ClampMenu(x, y, w, h, mw, mh)
		if cx < 0 || cy < 0 || cx+mw > w || cy+mh > h {
			t.Fatalf("(%d,%d) -> (%d,%d) leaves %dx%d for a %dx%d menu", x, y, cx, cy, w, h, mw, mh)
		}
		if x >= 0 && x+mw <= w && cx != x {
			t.Fatalf("x moved from %d to %d without need", x, cx)
		}
	})
}

func menuEnv(t *testing.T) (*DiffViewer, dialogs.Env, string) {
	t.Helper()
	v, env := dvOpen(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "internal", "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "a", "b.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ss := &store.SessionState{}
	ss.Meta.Directory = dir
	env.State.Sessions = map[string]*store.SessionState{"s1": ss}
	v.Render(env, 100, 24)
	return v, env, dir
}

func TestMenuOpensAtTheMenuKeyAndClosesOnEsc(t *testing.T) {
	v, env, _ := menuEnv(t)
	menuKey(v, env)
	if !v.MenuOpen() {
		t.Fatal("the menu key did not open the menu")
	}
	if got := strings.Join(v.MenuLabels(), "|"); got != "Mark reviewed|Copy path|Open file" {
		t.Fatalf("labels %q", got)
	}
	if !strings.Contains(dvText(v.Render(env, 100, 24)), "Copy path") {
		t.Fatal("the menu is not drawn")
	}
	press(v, env, "esc")
	if v.MenuOpen() {
		t.Fatal("esc left the menu open")
	}
	if strings.Contains(dvText(v.Render(env, 100, 24)), "Copy path") {
		t.Fatal("a closed menu is still drawn")
	}
}

func TestMenuOpenFileOnlyWhenTheFileExists(t *testing.T) {
	v, env, _ := menuEnv(t)
	v.selectFile(1) // README.md does not exist in the temp directory
	menuKey(v, env)
	if strings.Contains(strings.Join(v.MenuLabels(), "|"), "Open file") {
		t.Fatalf("Open file for a missing file: %v", v.MenuLabels())
	}
}

func TestRightClickOpensAtPointerAndSecondClickCloses(t *testing.T) {
	v, env, _ := menuEnv(t)
	// the tree row of README.md: header row 0, then the tree rows
	var row int
	for i, r := range v.tree {
		if r.File >= 0 && v.files[r.File].Path == "README.md" {
			row = i + v.bodyY
		}
	}
	v.Message(env, DiffMenuPointer{X: 3, Y: row})
	if !v.MenuOpen() || v.Selected() != "README.md" {
		t.Fatalf("open=%v selected=%q", v.MenuOpen(), v.Selected())
	}
	if v.menu.x != 3 || v.menu.y != row {
		t.Fatalf("menu at (%d,%d), want (3,%d)", v.menu.x, v.menu.y, row)
	}
	v.Message(env, DiffMenuPointer{X: 3, Y: row})
	if v.MenuOpen() {
		t.Fatal("a second right click left the menu open")
	}
	// near the bottom right corner the menu is clamped inside the screen
	v.Message(env, DiffMenuPointer{X: 3, Y: 22})
	v.menu = nil
	v.openMenu(env, 0, 99, 23)
	if v.menu.x+v.menu.w > 100 || v.menu.y+len(v.menu.items)+2 > 24 {
		t.Fatalf("menu outside the screen: %+v", v.menu)
	}
}

func TestMenuClickOutsideClosesAndEntriesRun(t *testing.T) {
	v, env, dir := menuEnv(t)
	menuKey(v, env)
	v.Mouse(env, dialogs.Mouse{X: 99, Y: 20})
	if v.MenuOpen() {
		t.Fatal("a click outside left the menu open")
	}
	// mark through the entry
	menuKey(v, env)
	press(v, env, "enter")
	if m, _ := v.Marked(); m != 1 {
		t.Fatalf("marked %d after Mark reviewed", m)
	}
	menuKey(v, env)
	if got := v.MenuLabels()[0]; got != "Mark not reviewed" {
		t.Fatalf("first entry %q", got)
	}
	// copy path through the keyboard
	press(v, env, "down")
	out := press(v, env, "enter")
	if len(out.Effects) != 1 || out.Effects[0].Kind != EffDiffCopyPath || out.Effects[0].Args["path"] != "internal/a/b.go" {
		t.Fatalf("copy effects %+v", out.Effects)
	}
	// open file through a click on the third entry
	menuKey(v, env)
	m := v.menu
	out = v.Mouse(env, dialogs.Mouse{X: m.x + 2, Y: m.y + 1 + 2})
	want := filepath.Join(dir, "internal", "a", "b.go")
	if len(out.Effects) != 1 || out.Effects[0].Kind != EffDiffOpenFile || out.Effects[0].Args["path"] != want {
		t.Fatalf("open effects %+v, want path %s", out.Effects, want)
	}
}

func TestJoinUnderRejectsEscapes(t *testing.T) {
	for _, p := range []string{"../x", "a/../../x", "/etc/passwd"} {
		if got := joinUnder("/work/proj", p); got != "" {
			t.Errorf("joinUnder(%q) = %q", p, got)
		}
	}
	if got := joinUnder("/work/proj", "a/b.go"); got != filepath.FromSlash("/work/proj/a/b.go") {
		t.Errorf("joinUnder = %q", got)
	}
}

func TestSpliceCellsKeepsWidth(t *testing.T) {
	line := "\x1b[31mabcdefghij\x1b[0m"
	got := spliceCells(line, 2, 3, "XYZ")
	if plainOf(got) != "abXYZfghij" {
		t.Fatalf("spliced %q", plainOf(got))
	}
}

func plainOf(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == 0x1b {
			for i < len(rs) && (rs[i] < '@' || rs[i] > '~' || rs[i] == '[') {
				i++
			}
			continue
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}

func TestSequenceGGAndFooterContinuation(t *testing.T) {
	v, env := dvOpen(t)
	v.Render(env, 100, 12)
	press(v, env, "G")
	if v.Top() == 0 {
		t.Fatal("G did not scroll")
	}
	press(v, env, "g")
	if v.Top() == 0 {
		t.Fatal("a lone g ran the action")
	}
	if foot := dvText(v.Render(env, 100, 12)); !strings.Contains(foot, "g …") || !strings.Contains(foot, "go to the start") {
		t.Fatalf("footer lacks the pending sequence:\n%s", foot)
	}
	press(v, env, "g")
	if v.Top() != 0 {
		t.Fatalf("g g left top at %d", v.Top())
	}
}

// menuKey presses the file menu key: the Chord_List of the action is empty (the
// reference viewer has no such chord), so the action runs directly. While the
// menu is open its own "." key closes it.
func menuKey(v *DiffViewer, env dialogs.Env) {
	if v.MenuOpen() {
		press(v, env, ".")
		return
	}
	v.Action(env, keys.ActDiffMenu)
}
