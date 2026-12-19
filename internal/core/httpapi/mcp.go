package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
)

// McpCreateRequest is the body of POST /api/mcp.
type McpCreateRequest struct {
	Name   string        `json:"name" jsonschema:"Name of the new server"`
	Server McpServerBody `json:"server" jsonschema:"Definition of the server"`
}

// McpServerBody has the JSON shape of config.MCPServer, with plain schema
// tags so it can be a request body.
type McpServerBody struct {
	Type    string            `json:"type" jsonschema:"local or remote"`
	Command []string          `json:"command,omitempty" jsonschema:"Command and arguments of a local server"`
	Cwd     string            `json:"cwd,omitempty" jsonschema:"Working directory of a local server"`
	Env     map[string]string `json:"env,omitempty" jsonschema:"Environment of a local server"`
	URL     string            `json:"url,omitempty" jsonschema:"Streamable HTTP URL of a remote server"`
	Headers map[string]string `json:"headers,omitempty" jsonschema:"Headers sent to a remote server"`
	Enabled *bool             `json:"enabled,omitempty" jsonschema:"Connect the server; true by default"`
	Timeout int               `json:"timeout,omitempty" jsonschema:"Seconds allowed to connect and to run one call"`
}

func (b McpServerBody) config() config.MCPServer {
	return config.MCPServer{Type: b.Type, Command: b.Command, Cwd: b.Cwd, Env: b.Env,
		URL: b.URL, Headers: b.Headers, Enabled: b.Enabled, Timeout: b.Timeout}
}

// McpResourceList is the answer of GET /api/mcp/resource. Errors holds the
// message of each server that could not list its resources.
type McpResourceList struct {
	Data   []mcp.Resource    `json:"data"`
	Errors map[string]string `json:"errors" jsonschema:"Server name to the reason its resources could not be listed"`
}

func init() {
	declare(
		contract.Op{ID: "mcp.list", Method: "GET", Path: "/api/mcp",
			Response: map[int]any{200: DataList[mcp.Status]{}}},
		contract.Op{ID: "mcp.create", Method: "POST", Path: "/api/mcp", Request: McpCreateRequest{},
			Response: map[int]any{201: mcp.Status{}}, Errors: []int{400, 409}},
		contract.Op{ID: "mcp.resource.list", Method: "GET", Path: "/api/mcp/resource",
			Response: map[int]any{200: McpResourceList{}}},
		contract.Op{ID: "mcp.delete", Method: "DELETE", Path: "/api/mcp/{name}",
			Response: map[int]any{204: nil}, Errors: []int{404}},
		contract.Op{ID: "mcp.connect", Method: "POST", Path: "/api/mcp/{name}/connect",
			Response: map[int]any{200: mcp.Status{}}, Errors: []int{404}},
		contract.Op{ID: "mcp.disconnect", Method: "POST", Path: "/api/mcp/{name}/disconnect",
			Response: map[int]any{200: mcp.Status{}}, Errors: []int{404}},
	)
}

// mcpList reports the state of every declared MCP server.
func (c *Core) mcpList(w http.ResponseWriter, r *http.Request) error {
	var items []mcp.Status
	if c.d.MCP != nil {
		items = c.d.MCP.Statuses()
	}
	return ok(w, http.StatusOK, list(items))
}

// ValidMCPServer reports why s is not a well-formed definition, or "".
func ValidMCPServer(s config.MCPServer) string {
	switch s.Type {
	case "local":
		if len(s.Command) == 0 || s.Command[0] == "" {
			return "a local server needs a command"
		}
	case "remote":
		if s.URL == "" {
			return "a remote server needs a url"
		}
	default:
		return "type must be local or remote"
	}
	return ""
}

func mcpNotFound(name string) error {
	return &codedError{code: CodeNotFound, message: "unknown mcp server " + name}
}

// mcpKnown reports whether name is declared in config or known to the manager.
func (c *Core) mcpKnown(name string) bool {
	if _, ok := c.cfg().MCP[name]; ok {
		return true
	}
	if c.d.MCP != nil {
		for _, s := range c.d.MCP.Statuses() {
			if s.Name == name {
				return true
			}
		}
	}
	return false
}

func (c *Core) mcpStatus(name string) mcp.Status {
	if c.d.MCP != nil {
		for _, s := range c.d.MCP.Statuses() {
			if s.Name == name {
				return s
			}
		}
	}
	return mcp.Status{Name: name, Status: mcp.StateConnecting, Auth: mcp.AuthNone}
}

// toPatchValue converts v to the generic JSON form a merge patch holds.
func toPatchValue(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	err = json.Unmarshal(b, &out)
	return out, err
}

func (c *Core) mcpCreate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[McpCreateRequest](r)
	if err != nil {
		return err
	}
	if req.Name == "" {
		return invalid("name", "must not be empty")
	}
	if why := ValidMCPServer(req.Server.config()); why != "" {
		return invalid("server", why)
	}
	if c.mcpKnown(req.Name) {
		return &codedError{code: CodeConflict, message: "mcp server " + req.Name + " already exists"}
	}
	val, err := toPatchValue(req.Server.config())
	if err != nil {
		return err
	}
	if err := c.patchConfig(ConfigPatch{"mcp": map[string]any{req.Name: val}}); err != nil {
		return err
	}
	return ok(w, http.StatusCreated, c.mcpStatus(req.Name))
}

func (c *Core) mcpDelete(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	if !c.mcpKnown(name) {
		return mcpNotFound(name)
	}
	if err := c.patchConfig(ConfigPatch{"mcp": map[string]any{name: nil}}); err != nil {
		return err
	}
	if c.d.Credentials != nil {
		if err := c.d.Credentials.Delete("mcp:" + name); err != nil {
			return err
		}
	}
	return noContent(w)
}

func (c *Core) mcpSetEnabled(w http.ResponseWriter, r *http.Request, enabled bool) error {
	name := r.PathValue("name")
	if !c.mcpKnown(name) {
		return mcpNotFound(name)
	}
	if err := c.patchConfig(ConfigPatch{"mcp": map[string]any{name: map[string]any{"enabled": enabled}}}); err != nil {
		return err
	}
	if enabled && c.d.MCP != nil {
		if c.mcpStatus(name).Status == mcp.StateFailed {
			if err := c.d.MCP.Reconnect(name); err != nil {
				return err
			}
		}
	}
	return ok(w, http.StatusOK, c.mcpStatus(name))
}

func (c *Core) mcpConnect(w http.ResponseWriter, r *http.Request) error {
	return c.mcpSetEnabled(w, r, true)
}

func (c *Core) mcpDisconnect(w http.ResponseWriter, r *http.Request) error {
	return c.mcpSetEnabled(w, r, false)
}

func (c *Core) mcpResourceList(w http.ResponseWriter, r *http.Request) error {
	out := McpResourceList{Data: []mcp.Resource{}, Errors: map[string]string{}}
	if c.d.MCP != nil {
		res, errs := c.d.MCP.Resources(r.Context())
		if res != nil {
			out.Data = res
		}
		for name, err := range errs {
			out.Errors[name] = err.Error()
		}
	}
	return ok(w, http.StatusOK, out)
}
