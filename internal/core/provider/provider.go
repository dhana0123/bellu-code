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
	Images     []Image    // user messages only
	// Blocks is the ordered content of an assistant message: text, tool
	// calls and replayable thinking. Adapters that replay thinking use it
	// when they send thinking; all others keep using Text and ToolCalls.
	Blocks []Block
}

// BlockKind is the type of a Block.
type BlockKind string

const (
	BlockText     BlockKind = "text"
	BlockToolUse  BlockKind = "tool_use"
	BlockThinking BlockKind = "thinking"          // Text + Signature
	BlockRedacted BlockKind = "redacted_thinking" // Data
)

// Block is one element of an assistant message's ordered content.
type Block struct {
	Kind      BlockKind
	Text      string    // BlockText, BlockThinking
	Signature string    // BlockThinking
	Data      string    // BlockRedacted
	Call      *ToolCall // BlockToolUse
}

// Effort is a Reasoning_Effort. The empty value means "no effort": nothing
// is mapped and adapters behave as before reasoning effort existed.
type Effort string

const (
	EffortNone   Effort = ""
	EffortOff    Effort = "off"
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
)

// ParseEffort accepts exactly "off", "low", "medium" and "high".
func ParseEffort(s string) (Effort, bool) {
	switch e := Effort(s); e {
	case EffortOff, EffortLow, EffortMedium, EffortHigh:
		return e, true
	}
	return EffortNone, false
}

// Image is an inline image attached to a user message.
type Image struct {
	MediaType string
	Data      []byte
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
	// ToolChoice is "" (the model decides) or ToolChoiceNone. With
	// ToolChoiceNone the tools are still sent so the request keeps the same
	// tool list; adapters whose API has no "none" option send no choice.
	ToolChoice ToolChoice
	MaxOut     int
	Options    map[string]any
	// Cache says where adapters place prompt cache hints. The zero value
	// is the default policy with caching on.
	Cache CachePlan
	// Reasoning is the effort of this request; "" and "off" map to nothing.
	Reasoning Effort
}

// ToolChoice tells the model whether it may call tools.
type ToolChoice string

const (
	ToolChoiceAuto ToolChoice = ""
	ToolChoiceNone ToolChoice = "none"
)

// Part is one element of a streamed response. It is one of TextDelta,
// ReasoningDelta, ReasoningEnd, RedactedReasoning, ToolInputStart,
// ToolInputDelta, ToolCall, Usage or Finish. Consumers ignore parts they do
// not handle.
type Part interface {
	isPart()
}

// TextDelta is an increment of assistant text.
type TextDelta struct{ Text string }

// ReasoningDelta is an increment of model reasoning text.
type ReasoningDelta struct{ Text string }

// ReasoningEnd ends the open thinking block. Signature is empty when the
// block had none.
type ReasoningEnd struct{ Signature string }

// RedactedReasoning is one redacted thinking block, in stream position.
type RedactedReasoning struct{ Data string }

// ToolInputStart announces a tool call whose arguments are still streaming.
// Adapters that stream arguments yield it before the call's ToolInputDelta
// parts; the matching ToolCall (same ID) ends the input. Adapters that only
// see complete calls yield no ToolInputStart, and consumers treat the
// ToolCall as both start and end.
type ToolInputStart struct{ ID, Name string }

// ToolInputDelta is an increment of the raw JSON arguments of the call ID.
// The ToolCall's Arguments stay authoritative.
type ToolInputDelta struct{ ID, Text string }

// ToolCall is a complete tool invocation requested by the model.
// Arguments holds the raw JSON arguments.
type ToolCall struct {
	ID        string
	Name      string
	Arguments []byte
}

// Usage reports token counts seen so far. InputTokens is the total input,
// including the tokens read from and written to the prompt cache.
type Usage struct {
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	// ReasoningTokens is the part of OutputTokens spent on reasoning, or 0
	// when the API does not report it.
	ReasoningTokens int
}

// FinishReason says why a response ended.
type FinishReason string

const (
	FinishStop      FinishReason = "stop"
	FinishToolCalls FinishReason = "tool_calls"
	FinishLength    FinishReason = "length"
	FinishError     FinishReason = "error"
	// FinishUnknown is a finish reason the adapter did not recognise. The
	// agent loop treats it as a retryable failure.
	FinishUnknown FinishReason = "unknown"
)

// Finish ends a response.
// The token counts follow the rules of Usage.
type Finish struct {
	Reason           FinishReason
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	ReasoningTokens  int
}

func (TextDelta) isPart()         {}
func (ReasoningDelta) isPart()    {}
func (ReasoningEnd) isPart()      {}
func (RedactedReasoning) isPart() {}
func (ToolInputStart) isPart()    {}
func (ToolInputDelta) isPart()    {}
func (ToolCall) isPart()          {}
func (Usage) isPart()             {}
func (Finish) isPart()            {}
