// Package plugin runs plugins: local programs declared in the config that
// add tools and take part in hook points. The host starts each plugin and
// speaks JSON-RPC 2.0 with it over stdin and stdout, one JSON message per
// line; stderr is kept for error reports. See docs/plugins.md.
//
// Requests from the host:
//
//	initialize   {protocol, name, project_dir, version} -> {tools, hooks, config, providers, skills}
//	tool/call    {tool, input, session_id, call_id}     -> {text, is_error, metadata}
//	hook/fire    HookEvent                              -> HookResult
//	model/stream ModelRequest                           -> {} after the model/part notifications
//
// Requests from the plugin:
//
//	permission/ask {session_id, action, target, save} -> {decision, feedback}
//
// Notifications from the host: shutdown, $/cancel {id}.
// Notifications from the plugin: log {level, message}, config/update
// {config}, model/part ModelPart.
package plugin

import (
	"encoding/json"

	"github.com/google/jsonschema-go/jsonschema"
)

// Protocol is the protocol version the host speaks.
const Protocol = 1

// Hook points a plugin may subscribe to.
const (
	PointPrompt     = "prompt"
	PointToolBefore = "tool.before"
	PointToolAfter  = "tool.after"
	PointPermission = "permission.evaluate"
	PointIdle       = "session.idle"
	PointRetry      = "retry"
	// PointShell can change the folder and environment of every shell
	// command, so a plugin gets it only with shell_env set in its config.
	PointShell = "shell.before"
	// PointContext runs before each model request.
	PointContext = "context"
)

// Points lists the hook points plugins may use.
var Points = []string{PointPrompt, PointToolBefore, PointToolAfter, PointPermission, PointIdle, PointRetry, PointShell, PointContext}

// InitializeParams is sent first.
type InitializeParams struct {
	Protocol   int    `json:"protocol"`
	Name       string `json:"name"`
	ProjectDir string `json:"project_dir"`
	Version    string `json:"version"`
}

// ToolSpec is a tool a plugin offers.
type ToolSpec struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	InputSchema *jsonschema.Schema `json:"input_schema,omitempty"`
}

// InitializeResult is the plugin's answer to initialize.
type InitializeResult struct {
	Tools []ToolSpec `json:"tools"`
	Hooks []string   `json:"hooks"`
	// Config is a partial Bellu config merged below the user's config
	// files while the plugin runs (see AllowedConfigKeys).
	Config json.RawMessage `json:"config,omitempty"`
	// Providers are model providers the plugin serves through model/stream.
	Providers []ProviderSpec `json:"providers,omitempty"`
	// Skills are skill folders, relative to the plugin's working folder.
	// A folder outside that folder is skipped with a warning.
	Skills []string `json:"skills,omitempty"`
	// ComposerStatus opts the plugin in to the composer/status call that
	// feeds the Composer footer.
	ComposerStatus bool `json:"composer_status,omitempty"`
}

// ComposerStatusParams are the params of composer/status.
type ComposerStatusParams struct {
	SessionID string `json:"session_id"`
	Dir       string `json:"dir"`
}

// ComposerStatusResult is the answer to composer/status.
type ComposerStatusResult struct {
	Items []StatusItem `json:"items"`
}

// ProviderSpec is a model provider served by a plugin.
type ProviderSpec struct {
	ID     string      `json:"id"`
	Name   string      `json:"name,omitempty"`
	Models []ModelSpec `json:"models"`
}

// ModelSpec is one model of a plugin provider.
type ModelSpec struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Context int    `json:"context,omitempty" jsonschema:"Context window in tokens"`
	Output  int    `json:"output,omitempty" jsonschema:"Output limit in tokens"`
}

// ConfigUpdate replaces the config layer of a plugin.
type ConfigUpdate struct {
	Config json.RawMessage `json:"config"`
}

// ModelRequest is one model call sent to a plugin provider.
type ModelRequest struct {
	RequestID  string         `json:"request_id"`
	Provider   string         `json:"provider"`
	Model      string         `json:"model"`
	System     []string       `json:"system,omitempty"`
	Messages   []ModelMessage `json:"messages"`
	Tools      []ToolSpec     `json:"tools,omitempty"`
	ToolChoice string         `json:"tool_choice,omitempty"`
	MaxOutput  int            `json:"max_output,omitempty"`
}

// ModelMessage is one message of a model request.
type ModelMessage struct {
	Role       string          `json:"role" jsonschema:"user, assistant or tool_result"`
	Text       string          `json:"text,omitempty"`
	ToolCalls  []ModelToolCall `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	IsError    bool            `json:"is_error,omitempty"`
}

// ModelToolCall is a tool call of the model.
type ModelToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// ModelPart is one streamed piece of a reply: text, reasoning, tool_call,
// usage or finish.
type ModelPart struct {
	RequestID    string          `json:"request_id"`
	Type         string          `json:"type"`
	Text         string          `json:"text,omitempty"`
	ID           string          `json:"id,omitempty"`
	Name         string          `json:"name,omitempty"`
	Arguments    json.RawMessage `json:"arguments,omitempty"`
	Reason       string          `json:"reason,omitempty" jsonschema:"stop, tool_calls or length (finish)"`
	InputTokens  int             `json:"input_tokens,omitempty"`
	OutputTokens int             `json:"output_tokens,omitempty"`
}

// ContextTool is a tool of a context event.
type ContextTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ToolEdit changes one tool at the context point.
type ToolEdit struct {
	Description *string `json:"description,omitempty"`
	Remove      bool    `json:"remove,omitempty"`
}

// ToolCallParams runs one tool.
type ToolCallParams struct {
	Tool      string          `json:"tool"`
	Input     json.RawMessage `json:"input"`
	SessionID string          `json:"session_id"`
	CallID    string          `json:"call_id"`
}

// ToolCallResult is the result of a tool call.
type ToolCallResult struct {
	Text     string         `json:"text"`
	IsError  bool           `json:"is_error,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// HookEvent is sent for each hook point a plugin subscribed to. Fields a
// point does not use are empty.
type HookEvent struct {
	Point     string          `json:"point"`
	SessionID string          `json:"session_id,omitempty"`
	Agent     string          `json:"agent,omitempty"`
	Tool      string          `json:"tool,omitempty"`
	CallID    string          `json:"call_id,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	Output    *string         `json:"output,omitempty"`
	Target    string          `json:"target,omitempty"`
	Effect    string          `json:"effect,omitempty"`
	Text      string          `json:"text,omitempty"`     // prompt
	Delivery  string          `json:"delivery,omitempty"` // prompt
	Outcome   string          `json:"outcome,omitempty"`  // session.idle
	// retry
	Attempt int    `json:"attempt,omitempty"`
	Error   string `json:"error,omitempty"`
	DelayMS int64  `json:"delay_ms,omitempty"`
	// shell.before
	Command string            `json:"command,omitempty"`
	Dir     string            `json:"dir,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	// context
	Model  string        `json:"model,omitempty"`
	System []string      `json:"system,omitempty"`
	Tools  []ContextTool `json:"tools,omitempty"`
}

// HookResult says what the plugin changes. Every field is optional.
type HookResult struct {
	// Error rejects a tool.before call with this text; elsewhere it is logged.
	Error string `json:"error,omitempty"`
	// Input replaces the call arguments (tool.before).
	Input json.RawMessage `json:"input,omitempty"`
	// Output replaces the result text (tool.after).
	Output *string `json:"output,omitempty"`
	// Effect replaces the permission effect: allow, ask or deny.
	Effect string `json:"effect,omitempty"`
	// Text and Delivery replace the prompt (prompt).
	Text     *string `json:"text,omitempty"`
	Delivery string  `json:"delivery,omitempty"`
	// Add stores prompts before the session goes idle (session.idle).
	Add []IdlePrompt `json:"add,omitempty"`
	// Cancel stops retrying; DelayMS replaces the wait (retry).
	Cancel  bool   `json:"cancel,omitempty"`
	DelayMS *int64 `json:"delay_ms,omitempty"`
	// Dir replaces the working folder; Env sets variables, and a null value
	// removes one (shell.before).
	Dir *string            `json:"dir,omitempty"`
	Env map[string]*string `json:"env,omitempty"`
	// System replaces the system blocks; SystemAppend adds blocks at the
	// end; Tools changes or removes tools by name (context).
	System       []string            `json:"system,omitempty"`
	SystemAppend []string            `json:"system_append,omitempty"`
	ToolEdits    map[string]ToolEdit `json:"tools,omitempty"`
}

// AskParams asks the user to approve an action of the plugin through the
// normal permission flow of a session. The permission key is
// <plugin>_<action>, so config rules may allow or deny it like a tool.
type AskParams struct {
	SessionID string   `json:"session_id"`
	Action    string   `json:"action"`
	Target    string   `json:"target,omitempty"`
	Save      []string `json:"save,omitempty"`
}

// AskResult is the answer: allow, reject (the user said no, maybe with
// feedback) or deny (a rule forbids it).
type AskResult struct {
	Decision string `json:"decision"`
	Feedback string `json:"feedback,omitempty"`
}

// IdlePrompt is a prompt a plugin adds at session.idle.
type IdlePrompt struct {
	Text     string `json:"text"`
	Delivery string `json:"delivery,omitempty"`
}

// LogParams is the log notification of a plugin.
type LogParams struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}
