package api

import (
	"context"
	"net/url"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// DiffTurn reads the changed files of a session with their patches. A non-empty
// messageID limits the answer to the turn of that message (the `message_id`
// query parameter of `GET /api/session/{id}/diff`); empty covers the session.
func (c *Client) DiffTurn(ctx context.Context, sessionID, messageID string) ([]wire.FileChange, error) {
	var v struct {
		Files []wire.FileChange `json:"files"`
	}
	q := url.Values{}
	q.Set("patch", "true")
	if messageID != "" {
		q.Set("message_id", messageID)
	}
	err := c.call(ctx, rDiff, []string{sessionID}, q, nil, &v)
	return v.Files, err
}
