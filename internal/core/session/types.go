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
	// PartNotice is a runtime notice shown in the timeline (for example
	// "reasoning was turned off"); it is never sent to the model.
	PartNotice = "notice"
)

// Notice describes a synthetic user message the runtime wrote.
type Notice struct {
	Source    string `json:"source"`               // "subagent", "shell"
	State     string `json:"state,omitempty"`      // completed, aborted, failed
	SessionID string `json:"session_id,omitempty"` // the child session for a subagent
}

// PartSecret is provider data of a part that must be replayed to the
// provider but never shown.
type PartSecret struct {
	Signature    string `json:"signature,omitempty"`
	RedactedData string `json:"redacted_data,omitempty"`
}

// ModelRef names the provider and model a session or message uses.
type ModelRef struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
}

// Revert marks a session as staged for revert to a message.
type Revert struct {
	MessageID string `json:"message_id"`
	// Snapshot is the work tree before the revert; unrevert restores the
	// reverted files from it. Empty when snapshots are off.
	Snapshot string `json:"snapshot,omitempty"`
	// Files are the files the revert restored, with their diff summary.
	Files []RevertFile `json:"files"`
	// Tracked is false when files were not restored (snapshots off, or a
	// revert that only hides messages).
	Tracked bool `json:"tracked"`
}

// RevertFile is one file a revert restored.
type RevertFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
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
	// TokensCacheRead and TokensCacheWrite are the parts of TokensInput
	// read from and written to the provider's prompt cache.
	TokensCacheRead  int64   `json:"tokens_cache_read"`
	TokensCacheWrite int64   `json:"tokens_cache_write"`
	Cost             float64 `json:"cost"`
	TimeCreated      int64   `json:"time_created"`
	TimeUpdated      int64   `json:"time_updated"`
	// TitleAuto is true while the title is the default one, which the
	// runtime may replace with a generated title; a rename clears it.
	TitleAuto bool `json:"title_auto"`
	// Directory is the working folder of the session when it was switched to
	// a git worktree; empty means the project folder.
	Directory string `json:"directory,omitempty"`
}

// CreateSession is the input of Store.CreateSession.
type CreateSession struct {
	ProjectID string
	ParentID  string  // set for subagent child sessions
	Title     *string // nil: use the default title
	Agent     string  // empty: DefaultAgent
	Model     *ModelRef
	Directory string // empty: no directory; set in the same insert
}

// DefaultAgent is the agent used when a session is created without one.
const DefaultAgent = "build"

// Message is one stored message. Seq is assigned by the store when the message
// is appended and is read back by Messages. ID must be set by the caller
// (see NewMessageID).
type Message struct {
	ID           string          `json:"id"`
	SessionID    string          `json:"session_id"`
	Seq          int64           `json:"seq"`
	Role         string          `json:"role"`
	TurnID       string          `json:"turn_id,omitempty"`
	Agent        string          `json:"agent,omitempty"`
	ProviderID   string          `json:"provider_id,omitempty"`
	ModelID      string          `json:"model_id,omitempty"`
	Outcome      string          `json:"outcome,omitempty"`
	Error        json.RawMessage `json:"error,omitempty"`
	TokensInput  *int64          `json:"tokens_input,omitempty"`
	TokensOutput *int64          `json:"tokens_output,omitempty"`
	// TokensCacheRead and TokensCacheWrite are the parts of TokensInput
	// read from and written to the prompt cache; Cost is the USD cost of the
	// response (see MessageCost).
	TokensCacheRead  *int64 `json:"tokens_cache_read,omitempty"`
	TokensCacheWrite *int64 `json:"tokens_cache_write,omitempty"`
	// TokensReasoning is the count of reasoning tokens, when the provider
	// reports it.
	TokensReasoning *int64   `json:"tokens_reasoning,omitempty"`
	Cost            *float64 `json:"cost,omitempty"`
	FinishReason    string   `json:"finish_reason,omitempty"`
	TimeCreated     int64    `json:"time_created"`
	TimeCompleted   *int64   `json:"time_completed,omitempty"`
	// SnapshotStart and SnapshotEnd are the work tree snapshots taken at the
	// start and end of an assistant step; ChangedFiles lists the paths that
	// differ between them.
	SnapshotStart string   `json:"snapshot_start,omitempty"`
	SnapshotEnd   string   `json:"snapshot_end,omitempty"`
	ChangedFiles  []string `json:"changed_files,omitempty"`
	// Synthetic marks a message the runtime wrote on the user's behalf.
	Synthetic bool `json:"synthetic,omitempty"`
	// ReasoningEffort is the effort of a user message; "" for none.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// Notice describes a synthetic user message the runtime wrote.
	Notice *Notice `json:"notice,omitempty"`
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
	// Secret holds provider data that must be replayed but never shown:
	// never published in events and never returned by the API.
	Secret *PartSecret `json:"-"`
}

// MessageWithParts is a message and its parts in ordinal order.
type MessageWithParts struct {
	Message Message `json:"message"`
	Parts   []Part  `json:"parts"`
}
