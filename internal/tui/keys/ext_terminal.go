package keys

// Terminal panel actions (Requirement 21.21 to 21.26). The panel is open as a
// dialog while it is shown, and a dialog takes every key, so the keys that act
// inside it are single chords in the dialog context. Alt plus punctuation is
// used because shells and full-screen programs rarely bind it; ctrl+] (the
// existing close action) stays the detach key. Showing the hidden panel is the
// session-context leader sequence <leader>~, next to the existing <leader>T.
const (
	// ActTerminalToggle shows the terminal panel, or hides it when it is shown
	// (the palette runs it from outside the panel). Hiding keeps the shells
	// connected.
	ActTerminalToggle Action = "panel.terminal_toggle"
	// ActTerminalHide hides the shown panel without disconnecting its shells.
	ActTerminalHide Action = "panel.terminal_hide"
	// ActTerminalFullscreen draws the panel across the whole terminal area, and
	// back to the normal size.
	ActTerminalFullscreen Action = "panel.terminal_fullscreen"
	// ActTerminalSelect opens the list of the session's Terminal_Tabs.
	ActTerminalSelect Action = "panel.terminal_select"
	// ActTerminalNew adds a Terminal_Tab with a new shell.
	ActTerminalNew Action = "panel.terminal_new"
	// ActTerminalTabs moves the focus to the Terminals, Shells and Subagents
	// tab row, where the left and right keys switch tabs.
	ActTerminalTabs Action = "panel.terminal_tabs"
)

func init() {
	RegisterGroup("terminal", []ExtAction{
		{ID: ActTerminalToggle, Title: "Toggle terminal panel", Ctx: CtxSession, Key: "<leader>~"},
		{ID: ActTerminalHide, Title: "Hide terminal panel", Ctx: CtxDialog, Key: "alt+`"},
		{ID: ActTerminalFullscreen, Title: "Terminal panel: full screen", Ctx: CtxDialog, Key: "alt+="},
		{ID: ActTerminalSelect, Title: "Terminal panel: select terminal", Ctx: CtxDialog, Key: "alt+;"},
		{ID: ActTerminalNew, Title: "Terminal panel: new terminal", Ctx: CtxDialog, Key: "alt+'"},
		{ID: ActTerminalTabs, Title: "Terminal panel: focus the tab row", Ctx: CtxDialog, Key: "alt+-"},
	})
}
