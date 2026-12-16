package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func init() {
	declare(contract.Op{ID: "message.list", Method: "GET", Path: "/api/session/{id}/message",
		Response: map[int]any{200: DataList[session.MessageWithParts]{}}, Errors: []int{404}})
}

// messageList returns the messages of a session with their parts, in
// sequence and ordinal order.
func (c *Core) messageList(w http.ResponseWriter, r *http.Request) error {
	msgs, err := c.d.Store.Messages(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, list(msgs))
}
