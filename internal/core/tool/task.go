package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// TaskName is the tool name the model calls.
const TaskName = "task"

// SubagentInfo names a subagent the task tool may start.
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
}

// SubagentResult is what a finished subagent hands back.
type SubagentResult struct {
	// SessionID is the child session.
	SessionID string
	// Text is the child's final text.
	Text string
}

// SubagentRunner runs subagents. The agent package implements it. RunSubagent
// must stop the child when ctx is cancelled.
type SubagentRunner interface {
	// Subagents lists the agents a call may name.
	Subagents() []SubagentInfo
	RunSubagent(ctx context.Context, req SubagentRequest) (SubagentResult, error)
}

// Task runs a subagent in a child session and returns its final text.
type Task struct {
	runner SubagentRunner
}

// NewTask builds the task tool on a runner.
func NewTask(runner SubagentRunner) *Task { return &Task{runner: runner} }

func (*Task) Name() string { return TaskName }

func (t *Task) Description() string {
	var b strings.Builder
	b.WriteString("Start a subagent in a child session to work on a task and return its final response.\n")
	b.WriteString("The subagent starts with fresh context, so include everything it needs in the prompt. ")
	b.WriteString("Its answer is returned as this tool's result and is not shown to the user.\n")
	if t.runner != nil {
		if subs := t.runner.Subagents(); len(subs) > 0 {
			b.WriteString("\nAvailable agents:\n")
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

func (*Task) InputSchema() *jsonschema.Schema {
	one := 1
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"agent":       {Type: "string", MinLength: &one, Description: "The type of specialized agent to use for this task"},
			"description": {Type: "string", Description: "A short 3-5 word label for the task"},
			"prompt":      {Type: "string", MinLength: &one, Description: "The task for the subagent to perform"},
		},
		Required: []string{"agent", "prompt"},
	}
}

type taskInput struct {
	Agent       string `json:"agent"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
}

// Target is the subagent name, matched by the task permission rule.
func (*Task) Target(input json.RawMessage) (Target, error) {
	var in taskInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Target{}, err
	}
	return Target{Kind: TargetName, Value: in.Agent}, nil
}

func (t *Task) Run(ctx context.Context, call Call) (Result, error) {
	var in taskInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if t.runner == nil {
		return ErrorResult("subagents are not available"), nil
	}
	known := false
	var names []string
	for _, s := range t.runner.Subagents() {
		names = append(names, s.Name)
		if s.Name == in.Agent {
			known = true
		}
	}
	if !known {
		return ErrorResult("Unknown subagent %q. Available: %s", in.Agent, strings.Join(names, ", ")), nil
	}
	res, err := t.runner.RunSubagent(ctx, SubagentRequest{
		ParentSessionID: call.SessionID,
		Agent:           in.Agent,
		Description:     in.Description,
		Prompt:          in.Prompt,
	})
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return ErrorResult("subagent %s failed: %v", in.Agent, err), nil
	}
	text := res.Text
	if strings.TrimSpace(text) == "" {
		text = "(the subagent returned no text)"
	}
	return Result{Text: text, Metadata: map[string]any{"session_id": res.SessionID, "agent": in.Agent}}, nil
}
