package dialogs

import (
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// EffMCPToggle asks the app to connect or disconnect one MCP server. Args:
// name, op ("connect" or "disconnect"). The result is MCPToggled.
const EffMCPToggle store.EffectKind = "dlg21_mcp_toggle"

// MCP toggle operations.
const (
	MCPOpConnect    = "connect"
	MCPOpDisconnect = "disconnect"
)

// KeyMCPToggle is the key that toggles the MCP server under the cursor.
const KeyMCPToggle = "tab"

// MCPToggled is the result of EffMCPToggle: the status the Core returned, or the
// Core error message (Requirements 21.63, 21.64).
type MCPToggled struct {
	Msg
	Name   string
	Server MCPServer
	Err    string
}

// MCP server states the dialog tells apart.
const (
	mcpConnected  = "connected"
	mcpConnecting = "connecting"
	mcpFailed     = "failed"
	mcpDisabled   = "disabled"
)

// needsAuth reports whether the server waits for authentication.
func (s MCPServer) needsAuth() bool {
	return s.Auth == "required" && s.Status != mcpConnected
}

// MCPStatusToken returns the Theme_Token of a server state: success for
// connected, error for failed, warning for needs authentication and text-weak
// for disabled (Requirement 21.62). Connecting uses warning.
func MCPStatusToken(s MCPServer) theme.Token {
	switch {
	case s.Status == mcpConnected:
		return tokSuccess
	case s.needsAuth(), s.Status == mcpConnecting:
		// Before failed: the Core reports a server that answered HTTP 401 as
		// failed with auth required, and the row reads "needs authentication".
		return tokWarning
	case s.Status == mcpFailed:
		return tokError
	}
	return tokWeak
}

// MCPStatusText is the label of a server state.
func MCPStatusText(s MCPServer) string {
	if s.needsAuth() {
		return "needs authentication"
	}
	return s.Status
}

// MCPToggleOp returns the operation the toggle key runs on s: disconnect for a
// connected server, connect for any other. A server that is connecting has none.
func MCPToggleOp(s MCPServer) string {
	switch s.Status {
	case mcpConnected:
		return MCPOpDisconnect
	case mcpConnecting:
		return ""
	}
	return MCPOpConnect
}

// mcpHint draws the right side of a row: the status in its token, the tool
// count of a connected server, and the Core error on the failed row.
func (d *MCPList) mcpHint(s MCPServer) string {
	text := MCPStatusText(s)
	if s.Status == mcpConnected {
		text += ", " + strconv.Itoa(s.Tools) + " tools"
	}
	if d.sty.noColor {
		return text // the words tell the states apart without color
	}
	return d.sty.paint(MCPStatusToken(s), text)
}

// rowError returns the error line shown under a row, "" when none.
func (d *MCPList) rowError(name string) string {
	if e := strings.TrimSpace(d.rowErrs[name]); e != "" {
		return d.sty.errLine(e)
	}
	return ""
}
