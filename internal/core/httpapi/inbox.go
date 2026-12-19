package httpapi

import (
	"net/http"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/google/jsonschema-go/jsonschema"
)

// InboxUpdateRequest is the body of PATCH /api/session/{id}/inbox/{item_id}.
type InboxUpdateRequest struct {
	Delivery string `json:"delivery,omitempty" jsonschema:"steer joins the running turn at its next step; queue starts a turn after it completes"`
	Text     string `json:"text,omitempty" jsonschema:"new text of a pending item; must not be empty after trimming"`
	Move     string `json:"move,omitempty" jsonschema:"up or down: swap the item with its neighbouring pending item"`
}

func deliveryEnum(s *jsonschema.Schema) {
	if p := s.Properties["delivery"]; p != nil {
		p.Enum = []any{session.DeliverySteer, session.DeliveryQueue}
	}
}

func moveEnum(s *jsonschema.Schema) {
	if p := s.Properties["move"]; p != nil {
		p.Enum = []any{"up", "down"}
	}
}

func init() {
	declare(
		contract.Op{ID: "inbox.list", Method: "GET", Path: "/api/session/{id}/inbox",
			Response: map[int]any{200: DataList[session.InboxItem]{}}, Errors: []int{404}},
		contract.Op{ID: "inbox.update", Method: "PATCH", Path: "/api/session/{id}/inbox/{item_id}",
			Request: InboxUpdateRequest{}, Response: map[int]any{200: session.InboxItem{}}, Errors: []int{400, 404, 409},
			Refine: func(req, _ *jsonschema.Schema) { deliveryEnum(req); moveEnum(req) }},
		contract.Op{ID: "inbox.cancel", Method: "DELETE", Path: "/api/session/{id}/inbox/{item_id}",
			Response: map[int]any{204: nil}, Errors: []int{404, 409}},
	)
}

// inboxList answers the pending items of a session in sequence order.
func (c *Core) inboxList(w http.ResponseWriter, r *http.Request) error {
	items, err := c.d.Store.PendingInbox(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, list(items))
}

// inboxItem loads an item of the session in the path. An item of another
// session counts as unknown.
func (c *Core) inboxItem(r *http.Request) (session.InboxItem, error) {
	id := r.PathValue("id")
	if _, err := c.d.Store.GetSession(r.Context(), id); err != nil {
		return session.InboxItem{}, err
	}
	it, err := c.d.Store.GetInbox(r.Context(), r.PathValue("item_id"))
	if err != nil {
		return session.InboxItem{}, err
	}
	if it.SessionID != id {
		return session.InboxItem{}, notFound("inbox item")
	}
	return it, nil
}

func (c *Core) inboxUpdate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[InboxUpdateRequest](r)
	if err != nil {
		return err
	}
	if req.Delivery == "" && req.Text == "" && req.Move == "" {
		return invalid("body", "delivery, text or move is required")
	}
	if req.Delivery != "" && req.Delivery != session.DeliverySteer && req.Delivery != session.DeliveryQueue {
		return invalid("delivery", "invalid")
	}
	if req.Move != "" && req.Move != "up" && req.Move != "down" {
		return invalid("move", "invalid")
	}
	if req.Text != "" && strings.TrimSpace(req.Text) == "" {
		return invalid("text", "required")
	}
	it, err := c.inboxItem(r)
	if err != nil {
		return err
	}
	if it.Status != session.InboxPending {
		return session.ErrNotPending
	}
	ctx := r.Context()
	out := it
	if req.Text != "" {
		if out, err = c.d.Store.UpdateInboxText(ctx, it.ID, req.Text); err != nil {
			return err
		}
	}
	if req.Delivery != "" {
		if out, err = c.d.Store.SetDelivery(ctx, it.ID, req.Delivery); err != nil {
			return err
		}
	}
	if req.Move != "" {
		if out, err = c.d.Store.MoveInbox(ctx, it.SessionID, it.ID, req.Move); err != nil {
			return err
		}
	}
	return ok(w, http.StatusOK, out)
}

func (c *Core) inboxCancel(w http.ResponseWriter, r *http.Request) error {
	it, err := c.inboxItem(r)
	if err != nil {
		return err
	}
	if _, err := c.d.Store.CancelInbox(r.Context(), it.ID); err != nil {
		return err
	}
	return noContent(w)
}
