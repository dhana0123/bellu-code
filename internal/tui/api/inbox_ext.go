package api

import (
	"context"
	"errors"
	"net/http"
)

// Routes of the queue management of the Queue_Panel (Requirements 21.55 and
// 21.56). Both are operations of api/openapi.json: inbox.update and
// inbox.cancel.
var (
	rInboxUpdate = route{"PATCH", "/api/session/{id}/inbox/{item_id}"}
	rInboxCancel = route{"DELETE", "/api/session/{id}/inbox/{item_id}"}
)

// Directions of InboxMove.
const (
	MoveUp   = "up"
	MoveDown = "down"
)

// InboxMove swaps a pending inbox item with its neighbour (`move` of
// inbox.update) and returns the item the Core reports. dir is MoveUp or
// MoveDown.
func (c *Client) InboxMove(ctx context.Context, sessionID, itemID, dir string) (InboxItem, error) {
	if dir != MoveUp && dir != MoveDown {
		return InboxItem{}, errors.New("api: inbox move must be up or down")
	}
	body := struct {
		Move string `json:"move"`
	}{dir}
	var v InboxItem
	err := c.call(ctx, rInboxUpdate, []string{sessionID, itemID}, nil, body, &v)
	return v, err
}

// InboxCancel removes a pending inbox item (inbox.cancel, answer 204).
func (c *Client) InboxCancel(ctx context.Context, sessionID, itemID string) error {
	return c.call(ctx, rInboxCancel, []string{sessionID, itemID}, nil, nil, nil)
}

// IsConflict reports whether err is a Core answer 409, which inbox.update and
// inbox.cancel give for an item that was already sent (Requirement 21.57).
func IsConflict(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusConflict
}
