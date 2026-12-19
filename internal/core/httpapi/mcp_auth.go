package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

// McpAuthStart is the answer of POST /api/mcp/{name}/auth.
type McpAuthStart struct {
	URL string `json:"url" jsonschema:"Authorization URL to open in a browser"`
}

// McpAuthCallbackQuery is the query of GET /api/mcp/auth/callback.
type McpAuthCallbackQuery struct {
	State string `json:"state" jsonschema:"State value issued by mcp.auth.start"`
	Code  string `json:"code" jsonschema:"Authorization code from the OAuth server"`
}

// The texts the callback answers. They carry no detail about the failure.
const (
	mcpAuthDone   = "Signed in. You can close this window."
	mcpAuthFailed = "Sign-in failed. Close this window and try again."
)

// The redirect URI sent to the OAuth server is mcp.OAuth.Redirect. The serve
// command sets it to this server's callback route: BELLU_PUBLIC_URL when set
// (for a server behind a proxy), otherwise the listener's address.
func init() {
	declare(
		contract.Op{ID: "mcp.auth.start", Method: "POST", Path: "/api/mcp/{name}/auth",
			Response: map[int]any{200: McpAuthStart{}}, Errors: []int{400, 404, 503}},
		// Public: the browser follows the OAuth redirect without the API
		// token. Single-use state is the only credential.
		contract.Op{ID: "mcp.auth.callback", Method: "GET", Path: "/api/mcp/auth/callback", Public: true,
			Query:    McpAuthCallbackQuery{},
			Response: map[int]any{200: nil}, Errors: []int{400}},
		contract.Op{ID: "mcp.auth.remove", Method: "DELETE", Path: "/api/mcp/{name}/auth",
			Response: map[int]any{204: nil}, Errors: []int{404, 503}},
	)
}

func (c *Core) mcpAuthStart(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	srv, declared := c.cfg().MCP[name]
	if !declared {
		return mcpNotFound(name)
	}
	if srv.Type != "remote" {
		return invalid("name", "OAuth applies to remote servers only")
	}
	if c.d.OAuth == nil || c.d.OAuth.Redirect == "" {
		return &codedError{code: CodeUnavailable, message: "oauth sign-in is not available"}
	}
	u, err := c.d.OAuth.Start(name, srv.URL)
	if err != nil {
		return &codedError{code: CodeBadGateway, message: err.Error()}
	}
	return ok(w, http.StatusOK, McpAuthStart{URL: u})
}

// errMcpAuthFailed is the 400 of the callback: the standard error body with a
// fixed message, never the cause, the state or the code.
var errMcpAuthFailed = &codedError{code: CodeValidationFailed, message: mcpAuthFailed}

func plainText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body + "\n"))
}

// mcpAuthCallback never logs or echoes the state or the code.
func (c *Core) mcpAuthCallback(w http.ResponseWriter, r *http.Request) error {
	if c.d.OAuth == nil {
		return errMcpAuthFailed
	}
	q := r.URL.Query()
	name, err := c.d.OAuth.Callback(r.Context(), q.Get("state"), q.Get("code"))
	if err != nil {
		return errMcpAuthFailed
	}
	if c.d.MCP != nil {
		// A server that is not failed needs no retry; errors are not shown.
		_ = c.d.MCP.Reconnect(name)
	}
	plainText(w, http.StatusOK, mcpAuthDone)
	return nil
}

func (c *Core) mcpAuthRemove(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	if !c.mcpKnown(name) {
		return mcpNotFound(name)
	}
	if c.d.OAuth == nil {
		return &codedError{code: CodeUnavailable, message: "oauth sign-in is not available"}
	}
	if err := c.d.OAuth.Remove(name); err != nil {
		return err
	}
	if c.d.MCP != nil {
		c.d.MCP.MarkAuthRequired(name)
	}
	return noContent(w)
}
