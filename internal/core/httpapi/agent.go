package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

// AgentEntry is one agent of GET /api/agent.
type AgentEntry struct {
	Name        string `json:"name"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Mode        string `json:"mode"`
	Model       string `json:"model,omitempty"`
	Color       string `json:"color,omitempty"`
	Hidden      bool   `json:"hidden"`
	Builtin     bool   `json:"builtin"`
}

func init() {
	declare(contract.Op{ID: "agent.list", Method: "GET", Path: "/api/agent",
		Response: map[int]any{200: DataList[AgentEntry]{}}})
}

func (c *Core) agentList(w http.ResponseWriter, r *http.Request) error {
	all := agent.Agents(c.cfg())
	out := []AgentEntry{}
	for _, name := range agent.Names(all) {
		a := all[name]
		out = append(out, AgentEntry{
			Name: a.Name, Label: a.Label, Description: a.Description, Mode: a.Mode, Model: a.Model,
			Color: a.Color, Hidden: a.Hidden, Builtin: a.Builtin,
		})
	}
	return ok(w, http.StatusOK, list(out))
}
