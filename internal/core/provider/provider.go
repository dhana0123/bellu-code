// Package provider defines the model provider interface, the streamed part
// types, typed errors and the shared idle reader used by every adapter.
package provider

import (
	"context"
	"iter"
)

// Provider streams one model response as ordered Parts. A successful stream
// ends with exactly one Finish. Failures are yielded as a *Error.
type Provider interface {
	ID() string
	NeedsCredentials() bool
	Stream(ctx context.Context, req Request) iter.Seq2[Part, error]
}

// Role is the author of a Message.
type Role string

const (
	RoleUser       Role = "user"
	RoleAssistant  Role = "assistant"
	RoleToolResult Role = "tool_result"
)

// Message is one entry of the conversation sent to a provider.
type Message struct {
	Role       Role
	Text       string
	ToolCalls  []ToolCall // assistant messages
	ToolCallID string     // tool_result messages
	IsError    bool       // tool_result messages
}

// ToolSpec describes a tool offered to the model.
type ToolSpec struct {
	Name        string
	Description string
	Schema      map[string]any // JSON schema of the arguments
}

// Request is a single provider call.
type Request struct {
	Model    string
	System   []string
	Messages []Message
	Tools    []ToolSpec
	MaxOut   int
	Options  map[string]any
}

// Part is one element of a streamed response. It is one of TextDelta,
// ReasoningDelta, ToolCall, Usage or Finish.
type Part interface {
	isPart()
}

// TextDelta is an increment of assistant text.
type TextDelta struct{ Text string }

// ReasoningDelta is an increment of model reasoning text.
type ReasoningDelta struct{ Text string }

// ToolCall is a complete tool invocation requested by the model.
// Arguments holds the raw JSON arguments.
type ToolCall struct {
	ID        string
	Name      string
	Arguments []byte
}

// Usage reports token counts seen so far.
type Usage struct {
	InputTokens  int
	OutputTokens int
}

// FinishReason says why a response ended.
type FinishReason string

const (
	FinishStop      FinishReason = "stop"
	FinishToolCalls FinishReason = "tool_calls"
	FinishLength    FinishReason = "length"
	FinishError     FinishReason = "error"
)

// Finish ends a response.
type Finish struct {
	Reason       FinishReason
	InputTokens  int
	OutputTokens int
}

func (TextDelta) isPart()      {}
func (ReasoningDelta) isPart() {}
func (ToolCall) isPart()       {}
func (Usage) isPart()          {}
func (Finish) isPart()         {}
