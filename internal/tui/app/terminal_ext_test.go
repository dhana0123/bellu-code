package app_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
)

// run runs a terminal panel action. New terminal, full screen and the tab row
// focus have an empty Chord_List (palette only), so the tests run them
// directly.
func alt(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModAlt} }

func run(a keys.Action) app.RunAction { return app.RunAction{Action: a} }

func (s *termServer) attaches() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attach
}

func closedCount(s *termServer, wait time.Duration) int {
	n := 0
	deadline := time.After(wait)
	for {
		select {
		case <-s.closed:
			n++
		case <-deadline:
			return n
		}
	}
}

// Requirement 21.22: the toggle key hides the panel without disconnecting the
// shell and shows it again as it was.
func TestTerminalHideKeepsTheShellConnected(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4)}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActPanelTerminal)
	press(h, "ls", "enter")
	eventually(t, "input at the shell", func() bool { return s.got() == "ls\r" })
	h.Send(run(keys.ActTerminalHide))
	if topKind(h) != "" {
		t.Fatalf("the hide key did not hide the panel:\n%s", frame(h))
	}
	if n := closedCount(s, 400*time.Millisecond); n != 0 {
		t.Fatalf("hiding closed %d connections", n)
	}
	press(h, "ctrl+x", "t") // show it again
	if topKind(h) != panels.KindTerminal {
		t.Fatalf("<leader>t did not show the panel:\n%s", frame(h))
	}
	f := frame(h)
	if !strings.Contains(f, "attached") || !strings.Contains(f, "ls") {
		t.Fatalf("the shell is not as it was:\n%s", f)
	}
	if s.attaches() != 1 {
		t.Fatalf("showing the panel attached again: %d attaches", s.attaches())
	}
	press(h, "pwd")
	eventually(t, "input after showing again", func() bool { return strings.HasSuffix(s.got(), "pwd") })
}

// Requirements 21.24 and 21.26: several Terminal_Tabs; the close key closes the
// shown one and its WebSocket.
func TestSeveralTerminalTabsAndCloseKey(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4)}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActPanelTerminal)
	h.Send(run(keys.ActTerminalNew))
	eventually(t, "the second attach", func() bool { return s.attaches() == 2 })
	if f := frame(h); !strings.Contains(f, "Terminals (2)") || !strings.Contains(f, "2:Terminal 2*") {
		t.Fatalf("two tabs not shown:\n%s", f)
	}
	press(h, "ctrl+]")
	if topKind(h) != panels.KindTerminal {
		t.Fatalf("closing one of two tabs closed the panel:\n%s", frame(h))
	}
	if n := closedCount(s, 2*time.Second); n != 1 {
		t.Fatalf("%d connections closed, want 1", n)
	}
	if f := frame(h); strings.Contains(f, "Terminals (2)") || !strings.Contains(f, "attached") {
		t.Fatalf("the first tab is not shown:\n%s", f)
	}
	press(h, "ctrl+]")
	if topKind(h) != "" {
		t.Fatalf("closing the last tab left the panel open:\n%s", frame(h))
	}
	if n := closedCount(s, 2*time.Second); n != 1 {
		t.Fatalf("%d connections closed after the last tab, want 1", n)
	}
}

// Requirement 21.23: the select key opens a Dialog with the tabs; the chosen
// tab gets the keys.
func TestSelectKeyListsTabsAndSendsKeysToTheChosenOne(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4)}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActPanelTerminal)
	h.Send(run(keys.ActTerminalNew))
	eventually(t, "the second attach", func() bool { return s.attaches() == 2 })
	h.Send(run(keys.ActTerminalSelect))
	if topKind(h) != panels.KindTerminalSelect {
		t.Fatalf("the select key did not open the list:\n%s", frame(h))
	}
	if f := frame(h); !strings.Contains(f, "1  Terminal 1") || !strings.Contains(f, "2  Terminal 2") {
		t.Fatalf("list:\n%s", f)
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyUp})
	press(h, "enter")
	if topKind(h) != panels.KindTerminal {
		t.Fatalf("choosing did not return to the panel (%q):\n%s", topKind(h), frame(h))
	}
	if f := frame(h); !strings.Contains(f, "1:Terminal 1*") {
		t.Fatalf("first tab not shown:\n%s", f)
	}
	press(h, "echo")
	eventually(t, "keys at the chosen shell", func() bool { return strings.Contains(s.got(), "echo") })
}

// Requirement 21.21: full screen fills the terminal area and restores the
// layout and the shell size.
func TestFullscreenKeyFillsTheTerminalAndRestores(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4)}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActPanelTerminal)
	if !strings.Contains(frame(h), "▄▄▄▄") {
		t.Fatalf("no box before full screen:\n%s", frame(h))
	}
	h.Send(alt('=')) // user binding, see panelPrefs
	f := frame(h)
	rows := strings.Split(f, "\n")
	if strings.Contains(f, "▄▄▄▄") || !strings.Contains(rows[0], "Terminals") {
		t.Fatalf("not full screen:\n%s", f)
	}
	eventually(t, "the full-size resize frame", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, r := range s.resizes {
			if r["cols"] == float64(100) && r["rows"] == float64(27) {
				return true
			}
		}
		return false
	})
	h.Send(alt('=')) // user binding, see panelPrefs
	if !strings.Contains(frame(h), "▄▄▄▄") {
		t.Fatalf("layout not restored:\n%s", frame(h))
	}
	eventually(t, "the restored size", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		r := s.resizes[len(s.resizes)-1]
		return r["cols"] != float64(100)
	})
}

// killCore is a Core whose shell list has one running command and whose kill
// call is recorded.
type killCore struct {
	*fakeCore
	mu     sync.Mutex
	killed []string
	err    error
}

func (k *killCore) Shells(context.Context) ([]api.ShellInfo, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	status := "running"
	if len(k.killed) > 0 && k.err == nil {
		status = "killed"
	}
	return []api.ShellInfo{{ID: "sh1", SessionID: "s1", Command: "npm run dev", Status: status}}, nil
}

func (k *killCore) Background(context.Context, string) ([]api.BackgroundChild, error) {
	return []api.BackgroundChild{{SessionID: "child1", ParentID: "s1", Agent: "explore"}}, nil
}

func (k *killCore) ShellKill(_ context.Context, id string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.killed = append(k.killed, id)
	return k.err
}

func killHarness(t *testing.T, k *killCore) *app.Headless {
	t.Helper()
	reg := app.NewRegistry()
	session.Register(reg, session.Deps{Profile: theme.Profile{NoColor: true}})
	app.RegisterCoreDialogs(reg, app.CoreDialogs{})
	app.RegisterPanels(reg, app.Panels{Profile: theme.Profile{NoColor: true}})
	runner := &app.Runner{API: k.fakeCore}
	app.RegisterPanelEffects(runner, &app.PanelEffects{API: k})
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: panelPrefs()}, 100, 30)
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	return h
}

func openShells(h *app.Headless) {
	openFromPalette(h, keys.ActPanelTerminal)
	h.Send(alt('-')) // user binding, see panelPrefs
	h.Send(tea.KeyPressMsg{Code: tea.KeyRight})
	h.Send(tea.KeyPressMsg{Code: tea.KeyDown})
}

// Requirement 21.27: the kill key stops a running shell after the user
// confirms, and the list shows the updated status.
func TestShellsTabKillsAfterConfirmation(t *testing.T) {
	k := &killCore{fakeCore: &fakeCore{}}
	h := killHarness(t, k)
	openShells(h)
	if f := frame(h); !strings.Contains(f, "[Shells]") || !strings.Contains(f, "running   npm run dev") {
		t.Fatalf("shell list:\n%s", f)
	}
	press(h, "x")
	if len(k.killed) != 0 || !strings.Contains(frame(h), "Kill npm run dev?") {
		t.Fatalf("no confirmation:\n%s", frame(h))
	}
	press(h, "y")
	if len(k.killed) != 1 || k.killed[0] != "sh1" {
		t.Fatalf("kill calls %v", k.killed)
	}
	if f := frame(h); !strings.Contains(f, "killed    npm run dev") {
		t.Fatalf("updated status not shown:\n%s", f)
	}
}

// Requirement 21.29: a rejected kill shows the Core message in an error toast
// and keeps the shell listed.
func TestRejectedKillShowsAnErrorToastAndKeepsTheShell(t *testing.T) {
	k := &killCore{fakeCore: &fakeCore{}, err: errors.New("shell sh1 is not running")}
	h := killHarness(t, k)
	openShells(h)
	press(h, "x", "y")
	var toast bool
	for _, ts := range h.State().Toasts {
		toast = toast || (ts.Level == store.ToastError && strings.Contains(ts.Text, "shell sh1 is not running"))
	}
	if !toast {
		t.Fatalf("no error toast: %+v\n%s", h.State().Toasts, frame(h))
	}
	if f := frame(h); !strings.Contains(f, "npm run dev") || !strings.Contains(f, "running") {
		t.Fatalf("shell dropped from the list:\n%s", f)
	}
}

// Requirement 21.28: selecting a subagent opens its child session.
func TestSubagentsTabOpensTheChildSession(t *testing.T) {
	k := &killCore{fakeCore: &fakeCore{}}
	h := killHarness(t, k)
	openFromPalette(h, keys.ActPanelTerminal)
	h.Send(alt('-')) // user binding, see panelPrefs
	h.Send(tea.KeyPressMsg{Code: tea.KeyRight})
	h.Send(tea.KeyPressMsg{Code: tea.KeyRight})
	h.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	if f := frame(h); !strings.Contains(f, "[Subagents]") || !strings.Contains(f, "running   explore  session child1") {
		t.Fatalf("subagents tab:\n%s", f)
	}
	press(h, "enter")
	if r := h.State().Route; r.Kind != store.RouteSession || r.SessionID != "child1" || topKind(h) != "" {
		t.Fatalf("child session not opened: route %+v, dialog %q", r, topKind(h))
	}
}

// Requirement 21.30: when the socket closes, the last screen stays with the
// disconnect line and the panel offers a new terminal.
func TestDisconnectedTerminalKeepsTheScreenAndStartsAnother(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4), dropAt: true}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActPanelTerminal)
	eventually(t, "the disconnect line", func() bool { return strings.Contains(frame(h), "Terminal disconnected") })
	f := frame(h)
	if !strings.Contains(f, "▌ $") || !strings.Contains(f, "n new terminal") {
		t.Fatalf("screen or offer missing:\n%s", f)
	}
	s.mu.Lock()
	s.dropAt = false
	s.mu.Unlock()
	press(h, "n")
	eventually(t, "the new terminal", func() bool {
		return strings.Contains(frame(h), "Terminals (2)") && strings.Contains(frame(h), "attached")
	})
}

// The new actions are in the palette and run from outside the panel.
func TestTerminalActionsRunFromThePalette(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4)}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActTerminalToggle)
	if topKind(h) != panels.KindTerminal {
		t.Fatalf("toggle did not show the panel:\n%s", frame(h))
	}
	h.Send(run(keys.ActTerminalHide))
	openFromPalette(h, keys.ActTerminalNew)
	if topKind(h) != panels.KindTerminal {
		t.Fatalf("new terminal did not show the panel:\n%s", frame(h))
	}
	eventually(t, "the second shell", func() bool { return s.attaches() == 2 })
	if f := frame(h); !strings.Contains(f, "Terminals (2)") {
		t.Fatalf("second tab not shown:\n%s", f)
	}
}

// The terminal panel is a pane in the reference TUI, so the Session leader
// sequences <leader>t, <leader>down and <leader>up work while it is shown, and
// the leader key and its second chord never reach the shell.
func TestLeaderChordsWorkWhileTheTerminalPanelIsShown(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4)}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActPanelTerminal)
	press(h, "ls")
	eventually(t, "input at the shell", func() bool { return s.got() == "ls" })

	press(h, "ctrl+x", "t") // toggle: hide
	if topKind(h) != "" {
		t.Fatalf("<leader>t did not hide the shown panel:\n%s", frame(h))
	}
	press(h, "ctrl+x", "t") // toggle: show
	if topKind(h) != panels.KindTerminal {
		t.Fatalf("<leader>t did not show the panel:\n%s", frame(h))
	}

	press(h, "ctrl+x", "down") // select terminal
	if topKind(h) != panels.KindTerminalSelect {
		t.Fatalf("<leader>down did not open the terminal list (%q):\n%s", topKind(h), frame(h))
	}
	press(h, "esc")
	if topKind(h) != panels.KindTerminal {
		t.Fatalf("closing the list did not return to the panel (%q):\n%s", topKind(h), frame(h))
	}

	press(h, "ctrl+x")
	h.Send(tea.KeyPressMsg{Code: tea.KeyUp}) // close the terminal pane
	if topKind(h) != "" {
		t.Fatalf("<leader>up did not close the panel:\n%s", frame(h))
	}
	if n := closedCount(s, 400*time.Millisecond); n != 0 {
		t.Fatalf("closing the pane closed %d connections", n)
	}
	if got := s.got(); got != "ls" {
		t.Fatalf("leader chords reached the shell: %q", got)
	}
}
