package session

// Tests of task 23.3 inside the Session_View: the pending permission marker,
// the code-mode Dialog opened by a click and by its action, and the click on a
// preview of a tool image.

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func codemodeRig(t *testing.T, w int) *rig {
	t.Helper()
	return newRig(t, w, 30,
		textMsg("m1", "s1", "user", 1, "compute"),
		toolMsg("m2", "s1", 2, "codemode", "completed", map[string]any{"code": "const x = 1+1;\nreturn x"},
			map[string]any{"output": `{"a":1}`}),
	)
}

func (r *rig) clickOn(t *testing.T, text string) {
	t.Helper()
	for y, l := range strings.Split(r.screen(), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			r.h.Send(tea.MouseClickMsg{X: len([]rune(l[:i])) + 1, Y: y, Button: tea.MouseLeft})
			return
		}
	}
	t.Fatalf("no %q on screen:\n%s", text, r.screen())
}

func TestClickOnACodemodeHeaderOpensTheExecuteDialog(t *testing.T) {
	for _, w := range []int{100, 150} { // without and with the docked sidebar
		r := codemodeRig(t, w)
		if w >= 150 {
			r.leader('b')
			r.want(t, "Changed files")
		}
		r.clickOn(t, "codemode")
		d := topDialog(t, r)
		if d.Kind != dialogs.KindCodeMode || d.Args["code"] != "const x = 1+1;\nreturn x" {
			t.Fatalf("width %d: dialog %+v", w, d)
		}
		r.want(t, "execute", "Completed", "Code", "Output", "1 │ const x = 1+1;", "2 │ return x", `"a": 1`)
		r.typ("c")
		r.want(t, "✓ copied")
		r.esc()
		if n := len(r.h.State().Dialogs); n != 0 {
			t.Fatalf("width %d: %d dialogs after esc", w, n)
		}
	}
}

func TestShowScriptDetailsActionOpensTheLastCodemodeCall(t *testing.T) {
	r := codemodeRig(t, 100)
	r.h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	r.h.Send(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if d := topDialog(t, r); d.Kind != dialogs.KindCodeMode {
		t.Fatalf("dialog %+v", d)
	}
	r.want(t, "execute")
}

func TestShowScriptDetailsWithoutACodemodeCallShowsAToast(t *testing.T) {
	r := newRig(t, 100, 30, textMsg("m1", "s1", "user", 1, "hi"))
	r.h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	r.h.Send(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if n := len(r.h.State().Dialogs); n != 0 {
		t.Fatalf("%d dialogs", n)
	}
	r.want(t, "No code-mode call in this session")
}

func TestPendingPermissionMarksTheRunningToolRowUntilReplied(t *testing.T) {
	r := newRig(t, 100, 30,
		textMsg("m1", "s1", "user", 1, "run"),
		toolMsg("m2", "s1", 2, "bash", "running", map[string]any{"command": "make deploy"}, nil),
	)
	r.wantNot(t, "? ")
	r.h.SendAll(store.PermissionRequested{Data: wire.PermissionRequest{ID: "r1", SessionID: "s1", Tool: "bash", Target: "make deploy"}})
	if !strings.Contains(r.screen(), "? ") {
		t.Fatalf("the running row has no ? marker:\n%s", r.screen())
	}
	r.h.SendAll(store.PermissionReplied{Data: wire.PermissionRepliedData{ID: "r1", SessionID: "s1", Reply: "reject"}})
	for _, l := range strings.Split(r.screen(), "\n") {
		if strings.Contains(l, "make deploy") && strings.Contains(l, "? ") {
			t.Fatalf("the marker stays after the reply: %q", l)
		}
	}
}

func TestClickOnAToolImagePreviewOpensTheImageDialogAtThatImage(t *testing.T) {
	px := func(i int) string {
		img := image.NewRGBA(image.Rect(0, 0, 1, 1))
		img.Set(0, 0, color.RGBA{uint8(60 * (i + 1)), 20, 30, 255})
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}
	atts := []any{}
	for i := 0; i < 3; i++ {
		atts = append(atts, map[string]any{"mime": "image/png", "name": "p" + string(rune('a'+i)) + ".png", "url": "data:image/png;base64," + px(i)})
	}
	r := newRig(t, 120, 40,
		textMsg("m1", "s1", "user", 1, "look"),
		toolMsg("m2", "s1", 2, "bash", "completed", map[string]any{"command": "snap"}, map[string]any{"attachments": atts}),
	)
	r.want(t, "[image pa.png", "[image pc.png")
	r.clickOn(t, "[image pb.png")
	d := topDialog(t, r)
	if d.Kind != tools.KindToolImage || d.Args["index"] != "1" || d.Args["part_id"] != "m2-p" {
		t.Fatalf("dialog %+v", d)
	}
}
