package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// SubagentHost runs the task tool's subagents. Each call creates a child
// session linked to the parent, runs a nested Runner and returns the child's
// final text. It implements tool.SubagentRunner.
type SubagentHost struct {
	Store    *session.Store
	Bus      *event.Bus
	Provider provider.Provider
	// Tools is the executor the child uses; it should run the same tools as
	// the parent.
	Tools ToolExecutor
	// Config returns the current config; it selects the subagents.
	Config func() config.Config
	// Model is the "provider/model" a child uses when its agent sets none.
	Model        string
	ContextLimit int
	OutputLimit  int
	Instructions func() []InstructionFile
	Coalesce     time.Duration
	MaxRetries   *int
	Clock        Clock
	Compaction   *CompactionSettings
}

var _ tool.SubagentRunner = (*SubagentHost)(nil)

// Subagents lists the agents a task call may name.
func (s *SubagentHost) Subagents() []tool.SubagentInfo {
	var cfg config.Config
	if s.Config != nil {
		cfg = s.Config()
	}
	var out []tool.SubagentInfo
	for _, a := range Subagents(cfg) {
		out = append(out, tool.SubagentInfo{Name: a.Name, Description: a.Description})
	}
	return out
}

// RunSubagent runs one child session to the end of its turn. Cancelling ctx
// aborts the child turn and waits for it to end.
func (s *SubagentHost) RunSubagent(ctx context.Context, req tool.SubagentRequest) (tool.SubagentResult, error) {
	var cfg config.Config
	if s.Config != nil {
		cfg = s.Config()
	}
	ag, ok := Agents(cfg)[req.Agent]
	if !ok || (ag.Mode != ModeSubagent && ag.Mode != ModeAll) {
		return tool.SubagentResult{}, fmt.Errorf("%w: %q is not a subagent", ErrUnknownAgent, req.Agent)
	}
	parent, err := s.Store.GetSession(ctx, req.ParentSessionID)
	if err != nil {
		return tool.SubagentResult{}, err
	}
	model := ag.Model
	if model == "" {
		model = s.Model
	}
	in := session.CreateSession{ProjectID: parent.ProjectID, ParentID: parent.ID, Agent: ag.Name}
	if title := strings.TrimSpace(req.Description); title != "" {
		t := fmt.Sprintf("%s (@%s subagent)", title, ag.Name)
		if v, err := session.ValidateTitle(t); err == nil {
			in.Title = &v
		}
	}
	if i := strings.IndexByte(model, '/'); i >= 0 {
		in.Model = &session.ModelRef{ProviderID: model[:i], ModelID: model[i+1:]}
	}
	child, err := s.Store.CreateSession(ctx, in)
	if err != nil {
		return tool.SubagentResult{}, err
	}
	r := NewRunner(Deps{
		Store: s.Store, Bus: s.Bus, SessionID: child.ID, Provider: s.Provider,
		Tools: s.Tools, Instructions: s.Instructions, Coalesce: s.Coalesce,
		MaxRetries: s.MaxRetries, Clock: s.Clock, Compaction: s.Compaction,
	})
	if _, err := r.Start(ctx, PromptInput{
		Text: req.Prompt, Agent: ag, Model: model,
		ContextLimit: s.ContextLimit, OutputLimit: s.OutputLimit,
	}); err != nil {
		return tool.SubagentResult{}, err
	}
	if err := r.Wait(ctx); err != nil {
		// Parent aborted: stop the child and wait for it to settle.
		r.Abort()
		_ = r.Wait(context.Background())
		return tool.SubagentResult{SessionID: child.ID}, err
	}
	msgs, err := s.Store.Messages(context.Background(), child.ID)
	if err != nil {
		return tool.SubagentResult{SessionID: child.ID}, err
	}
	text, outcome := finalText(msgs)
	switch outcome {
	case session.OutcomeAborted:
		return tool.SubagentResult{SessionID: child.ID}, errors.New("subagent was aborted")
	case session.OutcomeFailed:
		return tool.SubagentResult{SessionID: child.ID}, errors.New("subagent turn failed")
	}
	return tool.SubagentResult{SessionID: child.ID, Text: text}, nil
}

// finalText returns the text of the last assistant message that has any, and
// the outcome of the last assistant message.
func finalText(msgs []session.MessageWithParts) (text, outcome string) {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Message.Role != session.RoleAssistant {
			continue
		}
		if outcome == "" {
			outcome = m.Message.Outcome
		}
		var b strings.Builder
		for _, p := range m.Parts {
			if p.Type != session.PartText {
				continue
			}
			var d struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(p.Data, &d) == nil {
				b.WriteString(d.Text)
			}
		}
		if strings.TrimSpace(b.String()) != "" {
			return b.String(), outcome
		}
	}
	return "", outcome
}
