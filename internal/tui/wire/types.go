package wire

import (
	"encoding/json"
	"strings"
)

// ModelRef names a model.
type ModelRef struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
}

// Revert is the revert marker of a session.
type Revert struct {
	MessageID string       `json:"message_id"`
	Snapshot  string       `json:"snapshot,omitempty"`
	Tracked   bool         `json:"tracked"`
	Files     []RevertFile `json:"files"`
}

// RevertFile is one file of a Revert.
type RevertFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// SessionInfo is a session as listed and updated by the Core.
type SessionInfo struct {
	ID               string    `json:"id"`
	ProjectID        string    `json:"project_id"`
	Title            string    `json:"title"`
	TitleAuto        bool      `json:"title_auto"`
	Agent            string    `json:"agent"`
	Model            *ModelRef `json:"model,omitempty"`
	Directory        string    `json:"directory,omitempty"`
	DirectoryMissing bool      `json:"directory_missing,omitempty"`
	ParentID         string    `json:"parent_id,omitempty"`
	ForkedFrom       string    `json:"forked_from,omitempty"`
	Revert           *Revert   `json:"revert,omitempty"`
	Busy             bool      `json:"busy"`
	TokensInput      int64     `json:"tokens_input"`
	TokensOutput     int64     `json:"tokens_output"`
	TokensCacheRead  int64     `json:"tokens_cache_read"`
	TokensCacheWrite int64     `json:"tokens_cache_write"`
	Cost             float64   `json:"cost"`
	TimeCreated      int64     `json:"time_created"`
	TimeUpdated      int64     `json:"time_updated"`
}

// Notice marks a synthetic notice message.
type Notice struct {
	SessionID string `json:"session_id,omitempty"`
	Source    string `json:"source"`
	State     string `json:"state,omitempty"`
}

// Message is the message record without its parts.
type Message struct {
	ID               string          `json:"id"`
	SessionID        string          `json:"session_id"`
	Seq              int64           `json:"seq"`
	Role             string          `json:"role"`
	Agent            string          `json:"agent,omitempty"`
	ProviderID       string          `json:"provider_id,omitempty"`
	ModelID          string          `json:"model_id,omitempty"`
	ReasoningEffort  string          `json:"reasoning_effort,omitempty"`
	TurnID           string          `json:"turn_id,omitempty"`
	FinishReason     string          `json:"finish_reason,omitempty"`
	Outcome          string          `json:"outcome,omitempty"`
	Synthetic        bool            `json:"synthetic,omitempty"`
	Notice           *Notice         `json:"notice,omitempty"`
	ChangedFiles     []string        `json:"changed_files,omitempty"`
	Error            json.RawMessage `json:"error,omitempty"`
	Cost             float64         `json:"cost,omitempty"`
	TokensInput      int64           `json:"tokens_input,omitempty"`
	TokensOutput     int64           `json:"tokens_output,omitempty"`
	TokensReasoning  int64           `json:"tokens_reasoning,omitempty"`
	TokensCacheRead  int64           `json:"tokens_cache_read,omitempty"`
	TokensCacheWrite int64           `json:"tokens_cache_write,omitempty"`
	SnapshotStart    string          `json:"snapshot_start,omitempty"`
	SnapshotEnd      string          `json:"snapshot_end,omitempty"`
	TimeCreated      int64           `json:"time_created"`
	TimeCompleted    int64           `json:"time_completed,omitempty"`
}

// Part types the terminal UI renders specially. Any other type is kept in
// Part.Raw and shown as a generic row.
const (
	PartText      = "text"
	PartReasoning = "reasoning"
	PartTool      = "tool"
)

// Part is one part of a message. Data is the type-specific payload; Raw is the
// complete part as received, for unknown types and "view raw content".
type Part struct {
	ID          string          `json:"id"`
	MessageID   string          `json:"message_id"`
	SessionID   string          `json:"session_id"`
	Ordinal     int             `json:"ordinal"`
	Type        string          `json:"type"`
	CallID      string          `json:"call_id,omitempty"`
	Data        json.RawMessage `json:"data,omitempty"`
	TimeCreated int64           `json:"time_created"`
	TimeUpdated int64           `json:"time_updated"`

	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes the known fields and keeps the whole value in Raw.
func (p *Part) UnmarshalJSON(b []byte) error {
	type plain Part
	var v plain
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*p = Part(v)
	p.Raw = append(json.RawMessage(nil), b...)
	return nil
}

// Text returns the text of a text or reasoning part, "" for other parts or when
// the payload has no text.
func (p Part) Text() string {
	var d struct {
		Text string `json:"text"`
	}
	if len(p.Data) == 0 || json.Unmarshal(p.Data, &d) != nil {
		return ""
	}
	return d.Text
}

// WithText returns a copy of the part whose data text is text, keeping the other
// data fields. A full part replacing a delta-built part is a plain overwrite.
func (p Part) WithText(text string) Part {
	m := map[string]json.RawMessage{}
	if len(p.Data) > 0 {
		_ = json.Unmarshal(p.Data, &m)
		if m == nil {
			m = map[string]json.RawMessage{}
		}
	}
	m["text"], _ = json.Marshal(text)
	p.Data, _ = json.Marshal(m)
	p.Raw = nil
	return p
}

// ToolPart is the payload of a part of type "tool". Fields the Core does not
// send stay zero.
type ToolPart struct {
	Tool   string          `json:"tool"`
	Status string          `json:"status"`
	Input  json.RawMessage `json:"input,omitempty"`
	Output json.RawMessage `json:"output,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

// Tool decodes the payload of a tool part. ok is false for other part types or
// a payload that is not an object.
func (p Part) Tool() (t ToolPart, ok bool) {
	if p.Type != PartTool || len(p.Data) == 0 {
		return t, false
	}
	if json.Unmarshal(p.Data, &t) != nil {
		return ToolPart{}, false
	}
	return t, true
}

// MessageWithParts is a message with its parts in part order.
type MessageWithParts struct {
	Message Message `json:"message"`
	Parts   []Part  `json:"parts"`
}

// MessageList is the body of GET /api/session/{id}/message.
type MessageList struct {
	Data []MessageWithParts `json:"data"`
}

// Option is one answer option of a question item.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// QuestionItem is one question of a QuestionRequest.
type QuestionItem struct {
	Header   string   `json:"header"`
	Text     string   `json:"text"`
	Options  []Option `json:"options"`
	Multiple bool     `json:"multiple"`
}

// QuestionRequest is a pending question.
type QuestionRequest struct {
	ID        string         `json:"id"`
	SessionID string         `json:"session_id"`
	CallID    string         `json:"call_id,omitempty"`
	Kind      string         `json:"kind"`
	Items     []QuestionItem `json:"items"`
}

// PermissionRequest is a pending permission request.
type PermissionRequest struct {
	ID        string   `json:"id"`
	SessionID string   `json:"session_id"`
	Tool      string   `json:"tool"`
	Target    string   `json:"target"`
	Save      []string `json:"save,omitempty"`
}

// Permission reply values.
const (
	ReplyAllowOnce    = "allow-once"
	ReplyAllowAlways  = "allow-always"
	ReplyAllowProject = "allow-project"
	ReplyReject       = "reject"
)

// PermissionReply is the body of a permission reply.
type PermissionReply struct {
	Reply   string `json:"reply"`
	Message string `json:"message,omitempty"`
}

// QuestionReplyBody is the body of a question reply: one answer list per item.
type QuestionReplyBody struct {
	Answers [][]string `json:"answers"`
}

// FieldError names one invalid request field.
type FieldError struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// ErrorDetail is the error object of an ErrorBody.
type ErrorDetail struct {
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	Retryable bool         `json:"retryable"`
	Fields    []FieldError `json:"fields,omitempty"`
}

// ErrorBody is the body of every non-2xx answer.
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// Links are the account and console URLs of the Core.
type Links struct {
	Account string `json:"account,omitempty"`
	Console string `json:"console,omitempty"`
}

// Info is the body of the public info route.
type Info struct {
	Version string   `json:"version"`
	Links   Links    `json:"links"`
	Notices []string `json:"notices"`
}

// FileRef attaches a file to a prompt.
type FileRef struct {
	Kind     string `json:"kind"`
	Name     string `json:"name,omitempty"`
	Path     string `json:"path,omitempty"`
	Server   string `json:"server,omitempty"`
	UploadID string `json:"upload_id,omitempty"`
	URI      string `json:"uri,omitempty"`
}

// PromptRequest is the body of a prompt submission. Only the fields the
// terminal UI sets are declared; Text is the only required field.
type PromptRequest struct {
	Text            string    `json:"text,omitempty"`
	Agent           string    `json:"agent,omitempty"`
	Agents          []string  `json:"agents,omitempty"`
	Delivery        string    `json:"delivery,omitempty"`
	Files           []FileRef `json:"files,omitempty"`
	Model           *ModelRef `json:"model,omitempty"`
	ReasoningEffort string    `json:"reasoning_effort,omitempty"`
}

// PromptAccepted is the answer to an accepted prompt.
type PromptAccepted struct {
	InboxID   string `json:"inbox_id,omitempty"`
	MessageID string `json:"message_id,omitempty"`
	TurnID    string `json:"turn_id,omitempty"`
}

// ModelEntry is a model of the catalog.
type ModelEntry struct {
	ProviderID   string   `json:"provider_id"`
	ModelID      string   `json:"model_id"`
	Name         string   `json:"name"`
	ContextLimit int      `json:"context_limit"`
	OutputLimit  int      `json:"output_limit"`
	Efforts      []string `json:"efforts"`
	Reasoning    bool     `json:"reasoning"`
	ToolCall     bool     `json:"tool_call"`
	Attachments  bool     `json:"attachments"`
}

// ProviderEntry is a provider of the catalog.
type ProviderEntry struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	HasCredentials bool   `json:"has_credentials"`
	Usable         bool   `json:"usable"`
}

// AgentEntry is an agent the user can select.
type AgentEntry struct {
	Name        string `json:"name"`
	Label       string `json:"label,omitempty"`
	Mode        string `json:"mode"`
	Hidden      bool   `json:"hidden"`
	Builtin     bool   `json:"builtin"`
	Color       string `json:"color,omitempty"`
	Description string `json:"description,omitempty"`
	Model       string `json:"model,omitempty"`
}

// List is the {"data": [...]} envelope of list answers.
type List[T any] struct {
	Data []T `json:"data"`
}

// FileChange is one changed file of a session diff.
type FileChange struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch,omitempty"`
	Binary    bool   `json:"binary,omitempty"`
	Outside   bool   `json:"outside,omitempty"`
}

// ---- Event_Stream payloads (the data of each event) ----

// Envelope is one stream message after SSE parsing: the SSE id, the event type
// (a name from internal/core/event) and the undecoded data.
type Envelope struct {
	ID   uint64          `json:"id,omitempty"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// ServerResyncData: the replay window starts at OldestID; the client reloads.
type ServerResyncData struct {
	OldestID uint64 `json:"oldest_id"`
}

// SessionData wraps a session in session.created and session.updated.
type SessionData struct {
	Session SessionInfo `json:"session"`
}

// SessionDeletedData is the payload of session.deleted.
type SessionDeletedData struct {
	SessionID string `json:"session_id"`
}

// SessionIdleData is the payload of session.idle.
type SessionIdleData struct {
	SessionID string `json:"session_id"`
	TurnID    string `json:"turn_id"`
	Outcome   string `json:"outcome"`
}

// SessionErrorData is the payload of session.error.
type SessionErrorData struct {
	SessionID  string          `json:"session_id"`
	ProviderID string          `json:"provider_id"`
	ModelID    string          `json:"model_id"`
	Error      json.RawMessage `json:"error"`
}

// SessionRetryData is the payload of session.retry.
type SessionRetryData struct {
	SessionID string          `json:"session_id"`
	MessageID string          `json:"message_id"`
	Attempt   int             `json:"attempt"`
	DelayMS   int64           `json:"delay_ms"`
	At        int64           `json:"at"`
	Error     json.RawMessage `json:"error"`
}

// MessageUpdatedData is the payload of message.updated.
type MessageUpdatedData struct {
	Message Message `json:"message"`
}

// MessageRemovedData is the payload of message.removed.
type MessageRemovedData struct {
	SessionID string `json:"session_id"`
	MessageID string `json:"message_id"`
}

// PartUpdatedData is the payload of message.part.updated: a full part.
type PartUpdatedData struct {
	Part Part `json:"part"`
}

// PartDeltaData is the payload of text.delta and reasoning.delta: text to
// append to the part PartID.
type PartDeltaData struct {
	SessionID string `json:"session_id"`
	MessageID string `json:"message_id"`
	PartID    string `json:"part_id"`
	Delta     string `json:"delta"`
}

// ToolOutputDeltaData is the payload of tool.output.delta.
type ToolOutputDeltaData = PartDeltaData

// ToolInputStartedData is the payload of tool.input.started.
type ToolInputStartedData struct {
	SessionID string `json:"session_id"`
	MessageID string `json:"message_id"`
	PartID    string `json:"part_id"`
	CallID    string `json:"call_id"`
	Tool      string `json:"tool"`
}

// ToolInputDeltaData is the payload of tool.input.delta.
type ToolInputDeltaData struct {
	SessionID string `json:"session_id"`
	MessageID string `json:"message_id"`
	PartID    string `json:"part_id"`
	CallID    string `json:"call_id"`
	Delta     string `json:"delta"`
}

// ToolInputEndedData is the payload of tool.input.ended.
type ToolInputEndedData struct {
	SessionID string `json:"session_id"`
	MessageID string `json:"message_id"`
	PartID    string `json:"part_id"`
	CallID    string `json:"call_id"`
}

// SessionDiffData is the payload of session.diff.
type SessionDiffData struct {
	SessionID string       `json:"session_id"`
	MessageID string       `json:"message_id"`
	Files     []FileChange `json:"files"`
}

// PermissionRepliedData is the payload of permission.replied.
type PermissionRepliedData struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	Reply     string `json:"reply"`
}

// QuestionRepliedData is the payload of question.replied.
type QuestionRepliedData struct {
	ID        string     `json:"id"`
	SessionID string     `json:"session_id"`
	Dismissed bool       `json:"dismissed"`
	Answers   [][]string `json:"answers,omitempty"`
	Message   string     `json:"message,omitempty"`
}

// IsUnknownPartType reports whether the TUI has no dedicated row for the type.
func IsUnknownPartType(t string) bool {
	switch strings.TrimSpace(t) {
	case PartText, PartReasoning, PartTool:
		return false
	}
	return true
}
