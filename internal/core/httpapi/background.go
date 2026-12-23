package httpapi

import (
	"context"
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Subagents is what the core needs of the background subagents;
// *agent.SubagentHost implements it.
type Subagents interface {
	Background(parentID string) []agent.BackgroundChild
	StopChildren(parentID string) int
	// IsBackground reports whether a background result of session id is
	// still owed; crash recovery leaves those sessions to the subagent host.
	IsBackground(ctx context.Context, id string) bool
}

func init() {
	declare(contract.Op{ID: "session.background", Method: "GET", Path: "/api/session/{id}/background",
		Response: map[int]any{200: DataList[agent.BackgroundChild]{}}, Errors: []int{404}})
}

// sessionBackground lists the subagents a session runs in the background.
func (c *Core) sessionBackground(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := c.d.Store.GetSession(r.Context(), id); err != nil {
		return err
	}
	var items []agent.BackgroundChild
	if c.d.Subagents != nil {
		items = c.d.Subagents.Background(id)
	}
	return ok(w, http.StatusOK, list(items))
}

// Notify delivers text to a session's Inbox as a synthetic prompt with the
// default delivery, using the session's agent and model: a running turn
// takes it at its next step, an idle session starts a turn for it. The
// subagent host calls it when a background subagent ends; notice is stored
// on the Inbox item and the synthetic user message.
func (c *Core) Notify(ctx context.Context, id, text string, notice session.Notice) error {
	return c.submit(ctx, id, text, &notice, session.DeliverySteer)
}
