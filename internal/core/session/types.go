package session

import (
	"encoding/json"
	"errors"
)

var (
	// ErrNotFound is returned when a session, message or project id does not exist.
	ErrNotFound = errors.New("session: not found")
	// ErrInvalidTitle is returned when a title is empty after trimming or longer than MaxTitleLen characters.
	ErrInvalidTitle = errors.New("session: title must be 1-256 characters after trimming")
	// ErrInvalid is returned for other invalid input (missing ids, unknown roles or part types).
	ErrInvalid = errors.New("session: invalid input")
)

// MaxTitleLen is the maximum title length in characters.
const MaxTitleLen = 256

// Message roles.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// Message outcomes.
const (
	OutcomeCompleted = "completed"
	OutcomeAborted   = "aborted"
	OutcomeFailed    = "failed"
)

// Part types.
const (
	PartText       = "text"
	PartReasoning  = "reasoning"
	PartTool       = "tool"
	PartAttachment = "attachment"
	PartCompaction = "compaction"
	PartFinish     = "finish"
)

// ModelRef names the provider and model a session or message uses.
type ModelRef struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
}

// Revert marks a session as staged for revert to a message.
type Revert struct {
	MessageID string `json:"message_id"`
}

// Session is one stored session. Times are unix milliseconds.
type Session struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	ParentID     string    `json:"parent_id,omitempty"`
	ForkedFrom   string    `json:"forked_from,omitempty"`
	Title        string    `json:"title"`
	Agent        string    `json:"agent"`
	Model        *ModelRef `json:"model,omitempty"`
	Revert       *Revert   `json:"revert,omitempty"`
	TokensInput  int64     `json:"tokens_input"`
	TokensOutput int64     `json:"tokens_output"`
	Cost         float64   `json:"cost"`
	TimeCreated  int64     `json:"time_created"`
	TimeUpdated  int64     `json:"time_updated"`
}

// CreateSession is the input of Store.CreateSession.
type CreateSession struct {
	ProjectID string
	ParentID  string  // set for subagent child sessions
	Title     *string // nil: use the default title
	Agent     string  // empty: DefaultAgent
	Model     *ModelRef
}

// DefaultAgent is the agent used when a session is created without one.
const DefaultAgent = "build"

// Message is one stored message. Seq is assigned by the store when the message
// is appended and is read back by Messages. ID must be set by the caller
// (see NewMessageID).
type Message struct {
	ID            string          `json:"id"`
	SessionID     string          `json:"session_id"`
	Seq           int64           `json:"seq"`
	Role          string          `json:"role"`
	TurnID        string          `json:"turn_id,omitempty"`
	Agent         string          `json:"agent,omitempty"`
	ProviderID    string          `json:"provider_id,omitempty"`
	ModelID       string          `json:"model_id,omitempty"`
	Outcome       string          `json:"outcome,omitempty"`
	Error         json.RawMessage `json:"error,omitempty"`
	TokensInput   *int64          `json:"tokens_input,omitempty"`
	TokensOutput  *int64          `json:"tokens_output,omitempty"`
	FinishReason  string          `json:"finish_reason,omitempty"`
	TimeCreated   int64           `json:"time_created"`
	TimeCompleted *int64          `json:"time_completed,omitempty"`
}

// Part is one stored message part. ID must be set by the caller (see
// NewPartID). Ordinal is assigned by the store when a part is first inserted
// (next free ordinal in the message) and is read back by Messages.
type Part struct {
	ID          string          `json:"id"`
	MessageID   string          `json:"message_id"`
	SessionID   string          `json:"session_id"`
	Ordinal     int64           `json:"ordinal"`
	Type        string          `json:"type"`
	CallID      string          `json:"call_id,omitempty"`
	Data        json.RawMessage `json:"data"`
	TimeCreated int64           `json:"time_created"`
	TimeUpdated int64           `json:"time_updated"`
}

// MessageWithParts is a message and its parts in ordinal order.
type MessageWithParts struct {
	Message Message `json:"message"`
	Parts   []Part  `json:"parts"`
}
