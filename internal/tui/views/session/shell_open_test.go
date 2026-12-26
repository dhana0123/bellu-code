package session

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func shellRig(t *testing.T, w int) *rig {
	t.Helper()
	return newRig(t, w, 30,
		textMsg("m1", "s1", "user", 1, "run both"),
		toolMsg("m2", "s1", 2, "bash", "completed", map[string]any{"command": "npm run dev"}, map[string]any{"metadata": map[string]any{"shellID": "sh_1"}}),
		toolMsg("m3", "s1", 3, "shell", "completed", map[string]any{"command": "ls -l"},
			map[string]any{"output": "total 4\nnotes.txt", "metadata": map[string]any{"exit": 0}}),
		toolMsg("m4", "s1", 4, "read", "completed", map[string]any{"path": "a.go"}, map[string]any{"output": "package a"}),
	)
}

func topDialog(t *testing.T, r *rig) store.DialogState {
	t.Helper()
	ds := r.h.State().Dialogs
	if len(ds) == 0 {
		t.Fatalf("no dialog open:\n%s", r.screen())
	}
	return ds[len(ds)-1]
}

func (r *rig) selectMessage(n int) { // selects the message n places before the last (0 is the last)
	for i := 0; i < 6; i++ { // down to the last message, wherever the selection was
		r.alt(tea.KeyDown)
	}
	for i := 0; i < n; i++ {
		r.alt(tea.KeyUp)
	}
}

func (r *rig) messageActions() { r.h.Send(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}) }

func TestMessageActionsOffersViewShellOutputForAShellCall(t *testing.T) {
	r := shellRig(t, 100)
	// A background shell call: the item opens the dialog on its shell id.
	r.selectMessage(2) // m2
	r.messageActions()
	r.want(t, "Message actions", "View raw content", "View shell output")
	r.typ("view shell")
	r.enter()
	d := topDialog(t, r)
	if d.Kind != dialogs.KindShellOutput || d.Args["id"] != "sh_1" || d.Args["command"] != "npm run dev" {
		t.Fatalf("dialog %+v", d)
	}
	r.esc()
	// A shell call with no shell record: the dialog shows the tool's own output.
	r.selectMessage(1) // m3
	r.messageActions()
	r.typ("view shell")
	r.enter()
	d = topDialog(t, r)
	if d.Kind != dialogs.KindShellOutput || d.Args[dialogs.ShellStaticArg] != "1" || d.Args["command"] != "ls -l" ||
		d.Args["output"] != "total 4\nnotes.txt" || d.Args["exit"] != "0" {
		t.Fatalf("dialog %+v", d)
	}
	r.want(t, "Shell output", "$ ls -l", "exited (exit 0)", "notes.txt")
	r.esc()
	// Messages without a shell call do not offer it.
	for _, n := range []int{0, 3} { // m4 (read), m1 (user)
		r.selectMessage(n)
		r.messageActions()
		r.want(t, "Message actions", "View raw content")
		r.wantNot(t, "View shell output")
		r.esc()
	}
}

func TestEnterOnASelectedShellCallOpensTheShellOutputDialog(t *testing.T) {
	r := shellRig(t, 100)
	r.selectMessage(1) // m3, no shell record
	r.enter()
	d := topDialog(t, r)
	if d.Kind != dialogs.KindShellOutput || d.Args[dialogs.ShellStaticArg] != "1" || d.Args["command"] != "ls -l" {
		t.Fatalf("dialog %+v", d)
	}
	r.want(t, "Shell output", "total 4")
	r.esc()
	r.selectMessage(2) // m2, background shell
	r.enter()
	if d := topDialog(t, r); d.Args["id"] != "sh_1" {
		t.Fatalf("dialog %+v", d)
	}
	r.esc()
	// Enter on a message without a shell call, and Enter with text in the composer, do not open it.
	r.selectMessage(0) // m4
	r.enter()
	if n := len(r.h.State().Dialogs); n != 0 {
		t.Fatalf("%d dialogs after Enter on a read call", n)
	}
	r.selectMessage(1)
	r.typ("hi")
	r.enter()
	if n := len(r.h.State().Dialogs); n != 0 {
		t.Fatalf("Enter with text opened a dialog: %+v", r.h.State().Dialogs)
	}
}

func TestClickOnAShellToolRowOpensTheShellOutputDialog(t *testing.T) {
	for _, w := range []int{100, 150} { // without and with the docked sidebar
		r := shellRig(t, w)
		if w >= 150 {
			r.leader('b') // show the sidebar: the timeline moves right
			r.want(t, "Changed files")
		}
		rowOf := func(text string) (x, y int) {
			for y, l := range strings.Split(r.screen(), "\n") {
				if i := strings.Index(l, text); i >= 0 {
					return len([]rune(l[:i])) + 1, y
				}
			}
			t.Fatalf("width %d: no %q on screen:\n%s", w, text, r.screen())
			return 0, 0
		}
		click := func(text string) {
			x, y := rowOf(text)
			r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		}
		click("ls -l")
		d := topDialog(t, r)
		if d.Kind != dialogs.KindShellOutput || d.Args[dialogs.ShellStaticArg] != "1" || d.Args["command"] != "ls -l" {
			t.Fatalf("width %d: dialog %+v", w, d)
		}
		r.esc()
		click("npm run dev")
		if d := topDialog(t, r); d.Args["id"] != "sh_1" || d.Args["command"] != "npm run dev" {
			t.Fatalf("width %d: dialog %+v", w, d)
		}
		r.esc()
		// A click on another row selects its message and opens nothing.
		click("run both")
		if n := len(r.h.State().Dialogs); n != 0 {
			t.Fatalf("width %d: click on a user row opened %+v", w, r.h.State().Dialogs)
		}
		// The click selected the message of the row: Enter on a selected shell call opens it.
		click("ls -l")
		r.esc()
		r.enter()
		if d := topDialog(t, r); d.Args["command"] != "ls -l" {
			t.Fatalf("width %d: Enter after the click: %+v", w, d)
		}
	}
}

func TestStaticShellOutputDialogShowsTheToolOutputWithoutPolling(t *testing.T) {
	st := store.NewState()
	d := dialogs.NewShellOutputStatic(st, "make", "line 1\nline 2", "failed", "2")
	if d.Polling() {
		t.Fatal("a static dialog polls")
	}
	if got := d.Status(); got != "failed (exit 2)" {
		t.Fatalf("status %q", got)
	}
	if d.Text() != "line 1\nline 2" {
		t.Fatalf("text %q", d.Text())
	}
	out := strings.Join(d.Render(60, 12), "\n")
	for _, want := range []string{"$ make", "failed (exit 2)", "line 2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	big := strings.Repeat("x", dialogs.ShellOutputLimit+10)
	if got := dialogs.NewShellOutputStatic(st, "c", big, "exited", "").Text(); len(got) != dialogs.ShellOutputLimit {
		t.Fatalf("kept %d bytes", len(got))
	}
}

func TestShellDialogOfAToolPart(t *testing.T) {
	part := func(m wire.MessageWithParts) wire.Part { return m.Parts[0] }
	if _, ok := shellDialog(part(textMsg("m", "s", "user", 1, "x"))); ok {
		t.Fatal("a text part is not a shell call")
	}
	d, ok := shellDialog(part(toolMsg("m", "s", 1, "bash", "error", map[string]any{"command": "false"}, map[string]any{"error": "boom"})))
	if !ok || d.Args["status"] != "failed" || d.Args["output"] != "boom" {
		t.Fatalf("%+v %v", d, ok)
	}
	d, _ = shellDialog(part(toolMsg("m", "s", 1, "shell", "running", map[string]any{"command": "sleep 9"}, nil)))
	if d.Args["status"] != "running" || d.Args[dialogs.ShellStaticArg] != "1" {
		t.Fatalf("%+v", d)
	}
}
