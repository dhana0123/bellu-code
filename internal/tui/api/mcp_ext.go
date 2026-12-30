package api

import "context"

// Routes of the dialogs of Requirement 21 (MCP toggle and skill picker).
var rSkillActivate = route{"POST", "/api/session/{id}/skill"}

// MCPConnectStatus connects an MCP server and returns the status the Core
// reports (Requirement 21.63).
func (c *Client) MCPConnectStatus(ctx context.Context, name string) (MCPStatus, error) {
	var v MCPStatus
	err := c.call(ctx, rMCPConnect, []string{name}, nil, nil, &v)
	return v, err
}

// MCPDisconnectStatus disconnects an MCP server and returns the status the
// Core reports.
func (c *Client) MCPDisconnectStatus(ctx context.Context, name string) (MCPStatus, error) {
	var v MCPStatus
	err := c.call(ctx, rMCPDisconnect, []string{name}, nil, nil, &v)
	return v, err
}

// ActivateSkill activates an enabled skill in a session (Requirement 21.65).
func (c *Client) ActivateSkill(ctx context.Context, sessionID, name string) error {
	body := struct {
		Name string `json:"name"`
	}{name}
	return c.call(ctx, rSkillActivate, []string{sessionID}, nil, body, nil)
}
