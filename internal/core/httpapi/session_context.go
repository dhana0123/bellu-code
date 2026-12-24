package httpapi

import (
	"net/http"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// SessionContext is the answer of GET /api/session/{id}/context.
type SessionContext struct {
	Model    string                   `json:"model,omitempty" jsonschema:"provider/model the next turn uses; empty when none can be used"`
	Limit    int                      `json:"limit" jsonschema:"Context window of the model in tokens; 0 when unknown"`
	Used     int                      `json:"used" jsonschema:"Estimated tokens of the next request"`
	Measured bool                     `json:"measured" jsonschema:"True when the estimate starts from the input tokens the provider reported for the last step"`
	Parts    []agent.ContextUsagePart `json:"parts" jsonschema:"Estimated tokens per category, in display order; they add up to used"`
}

func init() {
	declare(contract.Op{ID: "session.context", Method: "GET", Path: "/api/session/{id}/context",
		Response: map[int]any{200: SessionContext{}}, Errors: []int{404}})
}

// sessionContext estimates what the next model request of a session holds,
// by category. Nothing is stored and no turn starts.
func (c *Core) sessionContext(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := r.PathValue("id")
	sess, err := c.d.Store.GetSession(ctx, id)
	if err != nil {
		return err
	}
	cfg := c.cfg()
	ag, _ := agent.Resolve(cfg, sess.Agent)
	out := SessionContext{}
	in := agent.ContextUsageInput{Agent: ag}
	if choice, err := c.resolver().Turn(sess.Model, ag.Model); err == nil {
		out.Model = choice.Ref()
		in.ProviderID, in.ModelID = choice.ProviderID, choice.ModelID
		for _, m := range c.models(cfg) {
			if m.ProviderID == choice.ProviderID && m.ID == choice.ModelID {
				out.Limit = m.Limit.Context
				in.ModelName, in.ModelFamily = m.Name, m.Family
				break
			}
		}
	}
	// The stored Instruction_Baseline is what turns send; before the first
	// turn there is none, and the current entries stand in for it.
	if _, started, err := c.d.Store.GetInstructionState(ctx, id); err == nil && started {
		base, err := c.d.Store.InstructionBaseline(ctx, id)
		if err != nil {
			return err
		}
		for _, v := range base {
			in.Entries = append(in.Entries, agent.InstructionEntry{Key: v.Key, Value: v.Value})
		}
	} else {
		env := c.environmentOf(id)
		in.Entries = agent.InstructionEntries(c.instructions(), &env, time.Now())
	}
	history, err := c.d.Store.Messages(ctx, id)
	if err != nil {
		return err
	}
	in.History = session.Visible(history, sess.Revert)
	var specs []provider.ToolSpec
	if c.d.Runner.Tools != nil {
		specs = c.d.Runner.Tools.Specs()
	}
	in.Tools = specs
	out.Parts, out.Used, out.Measured = agent.ContextUsage(in)
	return ok(w, http.StatusOK, out)
}
