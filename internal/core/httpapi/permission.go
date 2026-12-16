package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/google/jsonschema-go/jsonschema"
)

// PermissionListQuery filters GET /api/permission/request.
type PermissionListQuery struct {
	Session string `json:"session,omitempty" jsonschema:"Only requests of this session"`
}

// PermissionReply is the body of a permission reply.
type PermissionReply struct {
	Reply string `json:"reply"`
}

func init() {
	declare(
		contract.Op{ID: "permission.list", Method: "GET", Path: "/api/permission/request", Query: PermissionListQuery{},
			Response: map[int]any{200: DataList[permission.Request]{}}, Errors: []int{400}},
		contract.Op{ID: "permission.reply", Method: "POST", Path: "/api/session/{id}/permission/{request_id}/reply",
			Request: PermissionReply{}, Response: map[int]any{204: nil}, Errors: []int{400, 404},
			Refine: func(req, _ *jsonschema.Schema) {
				req.Properties["reply"].Enum = []any{permission.ReplyAllowOnce, permission.ReplyAllowAlways, permission.ReplyReject}
			}},
	)
}

func (c *Core) permissionList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[PermissionListQuery](r)
	if err != nil {
		return err
	}
	var items []permission.Request
	if c.d.Permissions != nil {
		items = c.d.Permissions.List(q.Session)
	}
	return ok(w, http.StatusOK, list(items))
}

// permissionReply answers a pending request. A request of another session
// counts as unknown, and nothing changes then.
func (c *Core) permissionReply(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[PermissionReply](r)
	if err != nil {
		return err
	}
	if c.d.Permissions == nil {
		return permission.ErrNotFound
	}
	id := r.PathValue("request_id")
	pending, found := c.d.Permissions.Get(id)
	if !found || pending.SessionID != r.PathValue("id") {
		return permission.ErrNotFound
	}
	if err := c.d.Permissions.Reply(id, req.Reply); err != nil {
		return err
	}
	return noContent(w)
}
