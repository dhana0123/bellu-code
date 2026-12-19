package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// SessionExport is the answer of GET /api/session/{id}/export.
type SessionExport struct {
	Version  int                        `json:"version" jsonschema:"Export format version, 1"`
	Session  SessionInfo                `json:"session"`
	Messages []session.MessageWithParts `json:"messages" jsonschema:"All messages with parts, including those a staged revert hides"`
	Stats    SessionStatsResponse       `json:"stats"`
}

func init() {
	declare(contract.Op{ID: "session.export", Method: "GET", Path: "/api/session/{id}/export",
		Response: map[int]any{200: SessionExport{}}, Errors: []int{404}})
}

// sessionExport answers a self-contained copy of a session. Messages are the
// same data message.list returns with include_reverted. Credentials are not
// part of stored messages, so none reach the export.
func (c *Core) sessionExport(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := r.PathValue("id")
	sess, err := c.d.Store.GetSession(ctx, id)
	if err != nil {
		return err
	}
	msgs, err := c.d.Store.Messages(ctx, id)
	if err != nil {
		return err
	}
	if msgs == nil {
		msgs = []session.MessageWithParts{}
	}
	stats, err := c.statsOf(ctx, id)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, SessionExport{Version: 1, Session: c.info(sess), Messages: msgs, Stats: stats})
}
