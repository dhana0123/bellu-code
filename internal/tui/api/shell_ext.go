package api

import "context"

// rShellKill is shell.kill in api/openapi.json: it stops a background shell
// command of the Core and answers 204 (Requirement 21.27). The terminal panel
// lists the commands with Shells and reads their status again after the call.
var rShellKill = route{"POST", "/api/shell/{id}/kill"}

// ShellKill stops the background shell command with the given id. A Core
// rejection (unknown id, a command that already ended) is returned as the Core
// error, so the caller can show its message.
func (c *Client) ShellKill(ctx context.Context, id string) error {
	return c.call(ctx, rShellKill, []string{id}, nil, nil, nil)
}
