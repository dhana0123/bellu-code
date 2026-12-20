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
	// Message is feedback for the model; only with reject.
	Message string `json:"message,omitempty" jsonschema:"Feedback for the model; only with reject, at most 4000 characters"`
}

// RuleListQuery filters GET /api/permission/rule.
type RuleListQuery struct {
	Project string `json:"project,omitempty" jsonschema:"Only rules of this project id"`
}

// RuleCreateRequest is the body of POST /api/permission/rule.
type RuleCreateRequest struct {
	Project string `json:"project_id" jsonschema:"Project the approval belongs to"`
	Tool    string `json:"tool" jsonschema:"Tool name, or * for every tool"`
	Pattern string `json:"pattern" jsonschema:"Glob over the call target; * matches every target"`
}

// RuleUpdateRequest is the body of PATCH /api/permission/rule/{rule_id}.
type RuleUpdateRequest struct {
	Tool    *string `json:"tool,omitempty"`
	Pattern *string `json:"pattern,omitempty"`
}

func init() {
	declare(
		contract.Op{ID: "permission.list", Method: "GET", Path: "/api/permission/request", Query: PermissionListQuery{},
			Response: map[int]any{200: DataList[permission.Request]{}}, Errors: []int{400}},
		contract.Op{ID: "permission.reply", Method: "POST", Path: "/api/session/{id}/permission/{request_id}/reply",
			Request: PermissionReply{}, Response: map[int]any{204: nil}, Errors: []int{400, 404},
			Refine: func(req, _ *jsonschema.Schema) {
				req.Properties["reply"].Enum = []any{permission.ReplyAllowOnce, permission.ReplyAllowAlways, permission.ReplyAllowProject, permission.ReplyReject}
				max := permission.MaxFeedback
				req.Properties["message"].MaxLength = &max
			}},
		contract.Op{ID: "permission.rule.list", Method: "GET", Path: "/api/permission/rule", Query: RuleListQuery{},
			Response: map[int]any{200: DataList[permission.Rule]{}}, Errors: []int{400}},
		contract.Op{ID: "permission.rule.create", Method: "POST", Path: "/api/permission/rule",
			Request: RuleCreateRequest{}, Response: map[int]any{201: permission.Rule{}}, Errors: []int{400},
			Refine: func(req, _ *jsonschema.Schema) {
				one, maxT, maxP := 1, 128, 4096
				req.Properties["project_id"].MinLength = &one
				req.Properties["tool"].MinLength, req.Properties["tool"].MaxLength = &one, &maxT
				req.Properties["pattern"].MinLength, req.Properties["pattern"].MaxLength = &one, &maxP
			}},
		contract.Op{ID: "permission.rule.update", Method: "PATCH", Path: "/api/permission/rule/{rule_id}",
			Request: RuleUpdateRequest{}, Response: map[int]any{200: permission.Rule{}}, Errors: []int{400, 404, 409},
			Refine: func(req, _ *jsonschema.Schema) {
				one, maxT, maxP := 1, 128, 4096
				req.Properties["tool"].MinLength, req.Properties["tool"].MaxLength = &one, &maxT
				req.Properties["pattern"].MinLength, req.Properties["pattern"].MaxLength = &one, &maxP
			}},
		contract.Op{ID: "permission.rule.delete", Method: "DELETE", Path: "/api/permission/rule/{rule_id}",
			Response: map[int]any{204: nil}, Errors: []int{404}},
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
	if req.Message != "" && req.Reply != permission.ReplyReject {
		return invalid("body.message", "reject_only")
	}
	if err := c.d.Permissions.ReplyWith(id, permission.ReplyInput{Value: req.Reply, Feedback: req.Message}); err != nil {
		return err
	}
	return noContent(w)
}

func (c *Core) permissionRuleList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[RuleListQuery](r)
	if err != nil {
		return err
	}
	if c.d.Permissions == nil {
		return ok(w, http.StatusOK, list([]permission.Rule{}))
	}
	rules, err := c.d.Permissions.Rules(q.Project)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, list(rules))
}

// permissionRuleCreate saves an approval. Only the project-wide one (tool
// and pattern "*") can be created this way; other approvals come from
// "Allow always" replies, which pick their patterns from the call.
func (c *Core) permissionRuleCreate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[RuleCreateRequest](r)
	if err != nil {
		return err
	}
	if req.Tool != permission.AnyTool || req.Pattern != "*" {
		return invalid("body.tool", "only_project_wide")
	}
	if c.d.Permissions == nil {
		return permission.ErrNotFound
	}
	rule, err := c.d.Permissions.AllowProject(req.Project)
	if err != nil {
		return err
	}
	return ok(w, http.StatusCreated, rule)
}

func (c *Core) permissionRuleUpdate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[RuleUpdateRequest](r)
	if err != nil {
		return err
	}
	if c.d.Permissions == nil {
		return permission.ErrNotFound
	}
	rule, err := c.d.Permissions.EditRule(r.PathValue("rule_id"), req.Tool, req.Pattern)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, rule)
}

func (c *Core) permissionRuleDelete(w http.ResponseWriter, r *http.Request) error {
	if c.d.Permissions == nil {
		return permission.ErrNotFound
	}
	if err := c.d.Permissions.Revoke(r.PathValue("rule_id")); err != nil {
		return err
	}
	return noContent(w)
}
