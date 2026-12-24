package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// SessionStatsResponse is the answer of GET /api/session/{id}/stats.
type SessionStatsResponse struct {
	Model    string `json:"model,omitempty" jsonschema:"provider/model the next turn uses; empty when none can be used"`
	Provider string `json:"provider,omitempty" jsonschema:"Provider id of the model"`
	Limit    int    `json:"limit" jsonschema:"Context window of the model in tokens; 0 when unknown"`
	agent.SessionStats
}

// SessionSystem is the answer of GET /api/session/{id}/system.
type SessionSystem struct {
	Blocks []string `json:"blocks" jsonschema:"System blocks of the next request, in order"`
}

// ModelImage describes an image of a model message without its data.
type ModelImage struct {
	MediaType string `json:"media_type"`
	Bytes     int    `json:"bytes" jsonschema:"Size of the image data in bytes"`
}

// ModelToolCall is a tool call of an assistant model message.
type ModelToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments" jsonschema:"Arguments as JSON text"`
}

// ModelMessage is a provider-form message with JSON-friendly fields.
type ModelMessage struct {
	Role       string          `json:"role"`
	Text       string          `json:"text"`
	ToolCalls  []ModelToolCall `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	IsError    bool            `json:"is_error,omitempty"`
	Images     []ModelImage    `json:"images,omitempty"`
}

// SessionModelMessages is the answer of GET /api/session/{id}/model-messages.
type SessionModelMessages struct {
	Messages []ModelMessage `json:"messages" jsonschema:"Messages after the last compaction in provider form, summary first"`
}

func init() {
	declare(
		contract.Op{ID: "session.stats", Method: "GET", Path: "/api/session/{id}/stats",
			Response: map[int]any{200: SessionStatsResponse{}}, Errors: []int{404}},
		contract.Op{ID: "session.system", Method: "GET", Path: "/api/session/{id}/system",
			Response: map[int]any{200: SessionSystem{}}, Errors: []int{404}},
		contract.Op{ID: "session.model_messages", Method: "GET", Path: "/api/session/{id}/model-messages",
			Response: map[int]any{200: SessionModelMessages{}}, Errors: []int{404}},
	)
}

// sessionStats answers the usage summary of a session.
func (c *Core) sessionStats(w http.ResponseWriter, r *http.Request) error {
	out, err := c.statsOf(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, out)
}

// statsOf builds the stats answer of a session; shared by session.stats and
// session.export.
func (c *Core) statsOf(ctx context.Context, id string) (SessionStatsResponse, error) {
	sess, err := c.d.Store.GetSession(ctx, id)
	if err != nil {
		return SessionStatsResponse{}, err
	}
	msgs, err := c.d.Store.Messages(ctx, id)
	if err != nil {
		return SessionStatsResponse{}, err
	}
	cfg := c.cfg()
	ag, _ := agent.Resolve(cfg, sess.Agent)
	out := SessionStatsResponse{SessionStats: agent.Stats(msgs, sess)}
	if choice, err := c.resolver().Turn(sess.Model, ag.Model); err == nil {
		out.Model = choice.Ref()
		out.Provider = choice.ProviderID
		for _, m := range c.models(cfg) {
			if m.ProviderID == choice.ProviderID && m.ID == choice.ModelID {
				out.Limit = m.Limit.Context
				break
			}
		}
	}
	return out, nil
}

// sessionSystem answers the system blocks the next request would hold.
func (c *Core) sessionSystem(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := r.PathValue("id")
	sess, err := c.d.Store.GetSession(ctx, id)
	if err != nil {
		return err
	}
	cfg := c.cfg()
	ag, _ := agent.Resolve(cfg, sess.Agent)
	if choice, err := c.resolver().Turn(sess.Model, ag.Model); err == nil {
		var name, family string
		for _, m := range c.models(cfg) {
			if m.ProviderID == choice.ProviderID && m.ID == choice.ModelID {
				name, family = m.Name, m.Family
				break
			}
		}
		ag.Prompt = agent.PromptForModel(ag, choice.ProviderID, choice.ModelID, name, family)
	}
	in := agent.RequestInput{Agent: ag}
	// The stored Instruction_Baseline is what turns send; before the first
	// turn the current entries stand in for it.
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
	if c.d.Runner.Tools != nil {
		in.Tools = c.d.Runner.Tools.Specs()
	}
	blocks := agent.SystemBlocks(in)
	if blocks == nil {
		blocks = []string{}
	}
	return ok(w, http.StatusOK, SessionSystem{Blocks: blocks})
}

// sessionModelMessages answers the messages the model sees, in provider form.
func (c *Core) sessionModelMessages(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := r.PathValue("id")
	sess, err := c.d.Store.GetSession(ctx, id)
	if err != nil {
		return err
	}
	history, err := c.d.Store.Messages(ctx, id)
	if err != nil {
		return err
	}
	history = session.Visible(history, sess.Revert)
	cfg := c.cfg()
	ag, _ := agent.Resolve(cfg, sess.Agent)
	images := false
	var providerID, modelID string
	if choice, err := c.resolver().Turn(sess.Model, ag.Model); err == nil {
		providerID, modelID = choice.ProviderID, choice.ModelID
		images = c.resolver().AcceptsImages(providerID, modelID)
	}
	msgs := agent.ModelMessages(history, images, providerID, modelID)
	out := SessionModelMessages{Messages: make([]ModelMessage, 0, len(msgs))}
	for _, m := range msgs {
		out.Messages = append(out.Messages, modelMessageOf(m))
	}
	return ok(w, http.StatusOK, out)
}

func modelMessageOf(m provider.Message) ModelMessage {
	o := ModelMessage{Role: string(m.Role), Text: m.Text, ToolCallID: m.ToolCallID, IsError: m.IsError}
	for _, tc := range m.ToolCalls {
		o.ToolCalls = append(o.ToolCalls, ModelToolCall{ID: tc.ID, Name: tc.Name, Arguments: string(tc.Arguments)})
	}
	for _, im := range m.Images {
		o.Images = append(o.Images, ModelImage{MediaType: im.MediaType, Bytes: len(im.Data)})
	}
	return o
}
