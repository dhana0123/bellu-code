package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// MessageListQuery filters GET /api/session/{id}/message.
type MessageListQuery struct {
	IncludeReverted bool `json:"include_reverted,omitempty" jsonschema:"Also list the messages a staged revert hides"`
}

func init() {
	declare(contract.Op{ID: "message.list", Method: "GET", Path: "/api/session/{id}/message", Query: MessageListQuery{},
		Response: map[int]any{200: DataList[session.MessageWithParts]{}}, Errors: []int{400, 404}})
}

// messageList returns the messages of a session with their parts, in
// sequence and ordinal order. Messages a staged revert hides are left out
// unless include_reverted is set.
func (c *Core) messageList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[MessageListQuery](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	msgs, err := c.d.Store.Messages(r.Context(), id)
	if err != nil {
		return err
	}
	if !q.IncludeReverted {
		if s, err := c.d.Store.GetSession(r.Context(), id); err == nil {
			msgs = session.Visible(msgs, s.Revert)
		}
	}
	return ok(w, http.StatusOK, list(msgs))
}
