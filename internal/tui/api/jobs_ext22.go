package api

import (
	"context"
	"errors"
)

// JobsData is what the Composer_Job_Tabs read from the Core for one session
// (Requirement 22.53): the background subagents of GET
// /api/session/{id}/background and the background shell commands of GET
// /api/shell that belong to the session.
type JobsData struct {
	Children []BackgroundChild
	Shells   []ShellInfo
	// ShellsErr is the message of a failed shell list while the subagent list
	// loaded; the Shells tab then lists nothing.
	ShellsErr string
}

// Jobs reads the background subagents and shell commands of a session. It
// fails only when the subagent list fails.
func (c *Client) Jobs(ctx context.Context, sessionID string) (JobsData, error) {
	if sessionID == "" {
		return JobsData{}, errors.New("no session")
	}
	children, err := c.Background(ctx, sessionID)
	if err != nil {
		return JobsData{}, err
	}
	out := JobsData{Children: children}
	shells, err := c.Shells(ctx)
	if err != nil {
		out.ShellsErr = err.Error()
		return out, nil
	}
	for _, s := range shells {
		if s.SessionID == sessionID {
			out.Shells = append(out.Shells, s)
		}
	}
	return out, nil
}
