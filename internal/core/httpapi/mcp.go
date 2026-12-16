package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
)

func init() {
	declare(contract.Op{ID: "mcp.list", Method: "GET", Path: "/api/mcp",
		Response: map[int]any{200: DataList[mcp.Status]{}}})
}

// mcpList reports the state of every declared MCP server.
func (c *Core) mcpList(w http.ResponseWriter, r *http.Request) error {
	var items []mcp.Status
	if c.d.MCP != nil {
		items = c.d.MCP.Statuses()
	}
	return ok(w, http.StatusOK, list(items))
}
