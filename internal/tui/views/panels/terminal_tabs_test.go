package panels

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

func act(a keys.Action) dialogs.Key { return dialogs.Key{Action: a} }

func kinds(es []store.Effect) []store.EffectKind {
	var out []store.EffectKind
	for _, e := range es {
		out = append(out, e.Kind)
	}
	return out
}

func attach(tm *Terminal) {
	tm.Update(TermEvent{ID: tm.ID(), Kind: TermAttached})
	tm.Drain()
}

func TestNewTerminalAddsAnotherShellAndKeepsTheOthersConnected(t *testing.T) {
	tm := attachedTerminal(t, 40, 8)
	first := tm.ID()
	tm.Key(act(keys.ActTerminalNew))
	es := tm.Drain().Effects
	// The first shell loses a row to the tab list; the new one starts at that size.
	if len(es) != 2 || es[0].Kind != EffTermAttach || es[0].Args["session_id"] != "s1" || es[0].Args["rows"] != "7" || es[1].Kind != EffTermResize {
		t.Fatalf("new terminal: %+v", es)
	}
	second := es[0].Args["term_id"]
	if second == "" || second == first || tm.Tabs() != 2 || tm.ID() != second {
		t.Fatalf("tabs %d, ids %q %q", tm.Tabs(), first, second)
	}
	attach(tm)
	// Output of the hidden first tab keeps drawing into its own screen.
	tm.hub.Event(TermEvent{ID: first, Kind: TermOutput, Data: []byte("from first")})
	tm.hub.Event(TermEvent{ID: second, Kind: TermOutput, Data: []byte("from second")})
	if got := tm.Lines()[0]; got != "from second" {
		t.Fatalf("shown tab: %q", got)
	}
	if got := tm.set.tabs[0].scr.Lines(false)[0]; got != "from first" {
		t.Fatalf("hidden tab: %q", got)
	}
	if !strings.Contains(strings.Join(tm.Render(60, 10), "\n"), "1:Terminal 1") {
		t.Fatalf("tab list missing:\n%s", strings.Join(tm.Render(60, 10), "\n"))
	}
	// Both shells get the size of the panel.
	tm.Update(dialogs.Resized{Cols: 50, Rows: 12})
	es = tm.Drain().Effects
	if len(es) != 2 || es[0].Kind != EffTermResize || es[1].Kind != EffTermResize || es[0].Args["term_id"] == es[1].Args["term_id"] {
		t.Fatalf("resize of every shell: %+v", es)
	}
	if es[0].Args["rows"] != "9" || es[0].Args["cols"] != "50" {
		t.Fatalf("size of the shells: %+v", es[0].Args)
	}
}

func TestHidingThePanelKeepsTheShellsAndReopeningShowsThem(t *testing.T) {
	hub := NewTermHub()
	tm := NewTerminalIn(hub, "s1@1", "s1", 40, 8, "ctrl+]")
	tm.Drain()
	id := tm.ID()
	attach(tm)
	hub.Event(TermEvent{ID: id, Kind: TermOutput, Data: []byte("$ ")})
	r := tm.Key(act(keys.ActTerminalHide))
	if !r.Done {
		t.Fatal("hide did not close the panel")
	}
	if es := tm.Drain().Effects; len(es) != 0 {
		t.Fatalf("hiding must not disconnect: %+v", es)
	}
	// Output arriving while hidden is applied by the hub and asks for the next read.
	fx := hub.Event(TermEvent{ID: id, Kind: TermOutput, Data: []byte("tick")})
	if len(fx) != 1 || fx[0].Kind != EffTermRead {
		t.Fatalf("hidden output: %+v", fx)
	}
	again := NewTerminalIn(hub, "s1@2", "s1", 40, 8, "ctrl+]")
	if es := again.Drain().Effects; len(es) != 0 {
		t.Fatalf("showing the panel again attached anew: %+v", es)
	}
	if again.ID() != id || !again.Attached() || again.Lines()[0] != "$ tick" {
		t.Fatalf("shown tab: id %q %q", again.ID(), again.Lines())
	}
	// The toggle action also hides.
	if !again.Key(act(keys.ActTerminalToggle)).Done {
		t.Fatal("toggle did not hide")
	}
}

func TestCloseKeyClosesOnlyTheShownTab(t *testing.T) {
	tm := attachedTerminal(t, 40, 8)
	first := tm.ID()
	tm.Key(act(keys.ActTerminalNew))
	second := tm.Drain().Effects[0].Args["term_id"]
	attach(tm)
	r := tm.Key(act(keys.ActTerminalClose))
	es := tm.Drain().Effects // the close, and the row the tab list gave back
	if r.Done || len(es) != 2 || es[0].Kind != EffTermClose || es[0].Args["term_id"] != second || es[1].Kind != EffTermResize {
		t.Fatalf("close shown tab: done=%v %+v", r.Done, es)
	}
	if tm.ID() != first || tm.Tabs() != 1 {
		t.Fatalf("next tab not shown: %q tabs %d", tm.ID(), tm.Tabs())
	}
	// Events of the closed tab are dropped.
	if fx := tm.hub.Event(TermEvent{ID: second, Kind: TermOutput, Data: []byte("x")}); len(fx) != 0 {
		t.Fatalf("event of a closed tab: %+v", fx)
	}
	r = tm.Key(act(keys.ActTerminalClose))
	es = tm.Drain().Effects
	if !r.Done || len(es) != 1 || es[0].Args["term_id"] != first {
		t.Fatalf("close last tab: done=%v %+v", r.Done, es)
	}
	if tm.hub.Tabs("s1") != 0 {
		t.Fatal("the session still has tabs")
	}
}

func TestSelectListsTheTabsAndSendsKeysToTheChosenOne(t *testing.T) {
	tm := attachedTerminal(t, 40, 8)
	first := tm.ID()
	tm.Key(act(keys.ActTerminalNew))
	tm.Drain()
	attach(tm)
	tm.hub.Event(TermEvent{ID: tm.ID(), Kind: TermOutput, Data: []byte("\x1b]0;logs\x07")})
	tm.Key(act(keys.ActTerminalSelect))
	em := tm.Drain()
	if len(em.Msgs) != 1 {
		t.Fatalf("msgs %+v", em.Msgs)
	}
	open, ok := em.Msgs[0].(store.DialogOpened)
	if !ok || open.Dialog.Kind != KindTerminalSelect || open.Dialog.Args["session"] != "s1" {
		t.Fatalf("select dialog request: %+v", em.Msgs[0])
	}
	e := selectFactory(dialogs.Env{}, open.Dialog)
	if e == nil {
		t.Fatal("no select dialog")
	}
	out := strings.Join(e.Dialog.Render(50, 8), "\n")
	if !strings.Contains(out, "1  Terminal 1") || !strings.Contains(out, "2  logs") {
		t.Fatalf("list:\n%s", out)
	}
	sel := e.Dialog.(*dialogs.Select)
	sel.SetCursor(0)
	res := e.Dialog.Key(ck("enter"))
	if !res.Done {
		t.Fatal("enter did not choose")
	}
	e.Done(dialogs.Env{}, res)
	tm.Key(ck("z"))
	es := tm.Drain().Effects
	if tm.ID() != first || len(es) != 1 || es[0].Kind != EffTermWrite || es[0].Args["term_id"] != first || es[0].Args["data"] != "z" {
		t.Fatalf("keys after select: id %q %+v", tm.ID(), es)
	}
}

func TestSelectWithoutTabsOpensNothing(t *testing.T) {
	if e := selectFactory(dialogs.Env{}, SelectDialogState("nobody")); e != nil {
		t.Fatal("dialog for a session without terminals")
	}
}

func TestDisconnectKeepsTheScreenAndOffersANewTerminal(t *testing.T) {
	tm := attachedTerminal(t, 50, 8)
	output(tm, "build output\r\n")
	id := tm.ID()
	tm.Update(TermEvent{ID: id, Kind: TermClosed, Err: "websocket: close 1006"})
	out := strings.Join(tm.Render(120, 12), "\n")
	for _, want := range []string{"build output", "Terminal disconnected", "The terminal connection dropped: websocket: close 1006", "n new terminal"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	tm.Key(ck("n"))
	es := tm.Drain().Effects
	if len(es) != 1 || es[0].Kind != EffTermAttach || tm.Tabs() != 2 || tm.ID() == id {
		t.Fatalf("new terminal after a drop: %+v tabs %d", es, tm.Tabs())
	}
	// The dropped tab keeps its last screen.
	if got := tm.set.tabs[0].scr.Lines(false)[0]; got != "build output" {
		t.Fatalf("last screen lost: %q", got)
	}
}

func TestTabRowShowsTheThreeTabsAndSwitchesWithLeftAndRight(t *testing.T) {
	tm := attachedTerminal(t, 50, 8)
	head := func() string { return tm.Render(70, 12)[0] }
	if h := head(); !strings.Contains(h, "[Terminals]") || !strings.Contains(h, "Shells") || !strings.Contains(h, "Subagents") {
		t.Fatalf("tab row %q", h)
	}
	tm.Key(act(keys.ActTerminalTabs))
	tm.Key(ck("right"))
	if h := head(); !strings.Contains(h, "[Shells]") {
		t.Fatalf("right: %q", h)
	}
	tm.Key(ck("right"))
	if h := head(); !strings.Contains(h, "[Subagents]") {
		t.Fatalf("right: %q", h)
	}
	tm.Key(ck("right")) // wraps
	if h := head(); !strings.Contains(h, "[Terminals]") {
		t.Fatalf("wrap: %q", h)
	}
	tm.Key(ck("left"))
	if h := head(); !strings.Contains(h, "[Subagents]") {
		t.Fatalf("left: %q", h)
	}
	// Left and right go to the shell while the tab row has no focus.
	tm.Key(ck("down"))
	tm.Key(ck("esc")) // back to Terminals
	tm.Drain()
	tm.Key(ck("left"))
	es := tm.Drain().Effects
	if len(es) != 1 || es[0].Args["data"] != "\x1b[D" {
		t.Fatalf("left must reach the shell: %+v", es)
	}
}

func TestActiveTabUsesThePrimaryToken(t *testing.T) {
	tm := attachedTerminal(t, 50, 8)
	tm.SetProfile(bellu(t, 24))
	h := tm.Render(70, 12)[0]
	if !strings.Contains(h, "\x1b["+fgOf(tokenRGB(t, "primary"))+"m"+"Terminals") {
		t.Fatalf("active tab not in the primary token: %q", h)
	}
}

func TestFullscreenUsesTheAreaAndRestores(t *testing.T) {
	hub := NewTermHub()
	hub.SetArea(100, 30)
	tm := NewTerminalIn(hub, "s1@1", "s1", 40, 8, "ctrl+]")
	tm.Drain()
	attach(tm)
	tm.Key(act(keys.ActTerminalFullscreen))
	es := tm.Drain().Effects
	if !tm.Fullscreen() || len(es) != 1 || es[0].Kind != EffTermResize || es[0].Args["cols"] != "100" || es[0].Args["rows"] != "28" {
		t.Fatalf("full screen: %v %+v", tm.Fullscreen(), es)
	}
	box := tm.Render(40, 10)
	frame := TakeFullFrame()
	if len(frame) != 30 || strings.Join(box, "") != "" {
		t.Fatalf("frame has %d rows, box %q", len(frame), box)
	}
	if TakeFullFrame() != nil {
		t.Fatal("a frame must be taken once")
	}
	tm.Key(act(keys.ActTerminalFullscreen))
	es = tm.Drain().Effects
	if tm.Fullscreen() || len(es) != 1 || es[0].Args["cols"] != "40" || es[0].Args["rows"] != "8" {
		t.Fatalf("restore: %v %+v", tm.Fullscreen(), es)
	}
	tm.Render(40, 10)
	if TakeFullFrame() != nil {
		t.Fatal("a normal panel published a full-screen frame")
	}
}

func TestHubToggleFullscreenAndNewTabFromOutsideThePanel(t *testing.T) {
	h := NewTermHub()
	if fx, ok := h.NewTab("s1"); ok || fx != nil {
		t.Fatal("new tab without a panel")
	}
	if !h.ToggleFullscreen("s1") || !h.Fullscreen("s1") {
		t.Fatal("toggle")
	}
	tm := NewTerminalIn(h, "s1@1", "s1", 40, 8, "ctrl+]")
	tm.Drain()
	fx, ok := h.NewTab("s1")
	if !ok || len(fx) != 1 || fx[0].Kind != EffTermAttach || h.Tabs("s1") != 2 || h.Active("s1") != 2 {
		t.Fatalf("new tab: %v %+v", ok, fx)
	}
	h.FocusTabs("s1")
	if again := NewTerminalIn(h, "s1@2", "s1", 40, 8, "x"); !again.tabFocus {
		t.Fatal("focus on the tab row not applied")
	}
}

func TestTerminalHintListsTheKeys(t *testing.T) {
	tm := attachedTerminal(t, 90, 8)
	tm.SetKeys(TermKeys{Hide: "alt+`", Full: "alt+=", Select: "alt+;", New: "alt+'", Tabs: "alt+-"})
	out := tm.Render(100, 12)
	last := out[len(out)-1]
	for _, w := range []string{"ctrl+] close", "alt+` hide", "alt+= full", "alt+; select", "alt+' new", "alt+- tabs"} {
		if !strings.Contains(last, w) {
			t.Fatalf("hint %q lacks %q", last, w)
		}
	}
}
