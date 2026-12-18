package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// SubagentName is the tool name the model calls. Its former name "task" is
// still read for permission rules, agent tool flags and stored parts.
const SubagentName = "subagent"

// SubagentInfo names a subagent the subagent tool may start.
type SubagentInfo struct {
	Name        string
	Description string
}

// SubagentRequest asks for one subagent run in a child session of
// ParentSessionID.
type SubagentRequest struct {
	ParentSessionID string
	Agent           string
	Description     string
	Prompt          string
	// Model is an optional "provider/model" for the child.
	Model string
	// SessionID, when set, names an existing child session of the parent
	// that receives Prompt instead of a new session.
	SessionID string
	// CallID is the id of the tool call.
	CallID string
	// Progress, when set, receives the child session id and agent as soon
	// as the child exists.
	Progress func(map[string]any)
	// Background returns as soon as the child's turn has started; the
	// result arrives in the parent's Inbox when the child finishes.
	Background bool
}

// SubagentResult is what a finished subagent hands back.
type SubagentResult struct {
	// SessionID is the child session.
	SessionID string
	// Text is the child's final text.
	Text string
	// Background is set when the child runs on in the background.
	Background bool
}

// SubagentRunner runs subagents. The agent package implements it. RunSubagent
// must stop the child when ctx is cancelled.
type SubagentRunner interface {
	// Subagents lists the agents a call may name.
	Subagents() []SubagentInfo
	RunSubagent(ctx context.Context, req SubagentRequest) (SubagentResult, error)
}

// Refusal is the error a SubagentRunner returns when it does not run a call
// (an unknown or primary agent, the depth limit, a session that is not a
// child of the caller). Its text is the tool result as is.
type Refusal string

func (r Refusal) Error() string { return string(r) }

// Subagent runs a subagent in a child session and returns its final text.
type Subagent struct {
	runner SubagentRunner
}

var _ PermissionKeyer = (*Subagent)(nil)

// NewSubagent builds the subagent tool on a runner.
func NewSubagent(runner SubagentRunner) *Subagent { return &Subagent{runner: runner} }

func (*Subagent) Name() string { return SubagentName }

// PermissionKey is the key subagent calls are checked under; the target is
// the agent id.
func (*Subagent) PermissionKey() string { return SubagentName }

func (t *Subagent) Description() string {
	var b strings.Builder
	b.WriteString("Hand a piece of work to a subagent, which runs it in a child session and returns its final response.\n")
	b.WriteString("A new subagent knows nothing of this conversation, so the prompt must hold everything it needs. ")
	b.WriteString("Its response comes back as this tool's result; the user does not see it.\n")
	b.WriteString("To send more work to a subagent that already ran, pass its session_id from the earlier result; it keeps its context.\n")
	b.WriteString("Set background to start a long task and keep working; its result arrives later as a message. Without it the call waits for the result.\n")
	if t.runner != nil {
		if subs := t.runner.Subagents(); len(subs) > 0 {
			b.WriteString("\nAgents:\n")
			for _, s := range subs {
				fmt.Fprintf(&b, "- %s", s.Name)
				if s.Description != "" {
					fmt.Fprintf(&b, ": %s", s.Description)
				}
				b.WriteString("\n")
			}
		}
	}
	return b.String()
}

func (*Subagent) InputSchema() *jsonschema.Schema {
	one := 1
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"agent":       {Type: "string", MinLength: &one, Description: "Name of the agent to run"},
			"description": {Type: "string", Description: "A label of a few words for the work"},
			"prompt":      {Type: "string", MinLength: &one, Description: "The work the subagent should do"},
			"model":       {Type: "string", Description: "Optional provider/model for the subagent"},
			"session_id":  {Type: "string", Description: "Session id of an earlier subagent run to continue"},
			"background":  {Type: "boolean", Description: "Return at once and keep working; the subagent's result arrives as a message when it finishes"},
		},
		Required: []string{"agent", "prompt"},
	}
}

type subagentInput struct {
	Agent       string `json:"agent"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
	Model       string `json:"model"`
	SessionID   string `json:"session_id"`
	Background  bool   `json:"background"`
}

// Target is the agent id, matched by the subagent permission rule and saved
// by allow-always.
func (*Subagent) Target(input json.RawMessage) (Target, error) {
	var in subagentInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Target{}, err
	}
	return Target{Kind: TargetName, Value: in.Agent}, nil
}

func (t *Subagent) Run(ctx context.Context, call Call) (Result, error) {
	var in subagentInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if t.runner == nil {
		return ErrorResult("subagents are not available"), nil
	}
	res, err := t.runner.RunSubagent(ctx, SubagentRequest{
		ParentSessionID: call.SessionID,
		Agent:           in.Agent,
		Description:     in.Description,
		Prompt:          in.Prompt,
		Model:           strings.TrimSpace(in.Model),
		SessionID:       strings.TrimSpace(in.SessionID),
		CallID:          call.ID,
		Progress:        call.Progress,
		Background:      in.Background,
	})
	var meta map[string]any
	if res.SessionID != "" {
		meta = map[string]any{"session_id": res.SessionID, "agent": in.Agent}
	}
	if err != nil {
		if ctx.Err() != nil {
			return Result{Metadata: meta}, ctx.Err()
		}
		var refused Refusal
		if errors.As(err, &refused) {
			return Result{Text: string(refused), IsError: true, Metadata: meta}, nil
		}
		r := ErrorResult("subagent %s failed: %v", in.Agent, err)
		r.Metadata = meta
		return r, nil
	}
	if res.Background {
		meta["background"] = true
		return Result{Text: fmt.Sprintf("Started subagent %s in the background (session_id: %s). "+
			"Its result arrives as a message in this session when it finishes; keep working meanwhile.", in.Agent, res.SessionID),
			Metadata: meta}, nil
	}
	text := res.Text
	if strings.TrimSpace(text) == "" {
		text = "(the subagent returned no text)"
	}
	text += "\n\nsession_id: " + res.SessionID
	return Result{Text: text, Metadata: meta}, nil
}
