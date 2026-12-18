// Package hook runs in-process Go handlers at fixed points of the agent
// runtime. Handlers are registered in code at wiring time; plugins from the
// config take part through handlers the plugin package registers. The
// package imports only the standard library, so every runtime package may
// fire hooks without an import cycle.
package hook

import (
	"context"
	"encoding/json"
	"time"
)

// Point names a place in the runtime where handlers run.
type Point string

const (
	// Prompt runs before a prompt is stored in the Inbox. Handlers may change
	// Event.Prompt.Text and Event.Prompt.Delivery.
	Prompt Point = "prompt"
	// ToolBefore runs before a tool call is checked and run. A handler error
	// rejects the call: the tool does not run and the error text is the call's
	// error result. Handlers may change Event.Input.
	ToolBefore Point = "tool.before"
	// ToolAfter runs after a tool call succeeded. Handlers may change
	// *Event.Output and Event.Metadata.
	ToolAfter Point = "tool.after"
	// PermissionEvaluate runs after the rules decided a call and before the
	// user is asked. Handlers may change *Event.Effect to allow, ask or deny.
	PermissionEvaluate Point = "permission.evaluate"
	// Retry runs before the runtime waits to retry a failed model request.
	// Handlers may set Event.Retry.Cancel or change Event.Retry.Delay.
	Retry Point = "retry"
	// SessionIdle runs when a session is about to go idle. Handlers may append
	// prompts to Event.Idle.Add; they are stored as Inbox items.
	SessionIdle Point = "session.idle"
	// ShellBefore runs before the shell tool starts a command. Handlers may
	// change Event.Shell.Dir and Event.Shell.Env.
	ShellBefore Point = "shell.before"
	// Context runs before each model request. Handlers may change the system
	// blocks and the descriptions of the tools on offer, or remove tools;
	// a removed tool cannot be called in that step.
	Context Point = "context"
)

// Points lists every hook point.
var Points = []Point{Prompt, ToolBefore, ToolAfter, PermissionEvaluate, Retry, SessionIdle, ShellBefore, Context}

// Effect values of permission.evaluate.
const (
	EffectAllow = "allow"
	EffectAsk   = "ask"
	EffectDeny  = "deny"
)

// Event is what a handler receives. It is passed by pointer and handlers edit
// it in place; the fields a point does not use are zero.
type Event struct {
	Point     Point
	SessionID string
	// Agent is the selected agent's name, when known.
	Agent string
	// Tool and CallID identify the call of tool.before, tool.after and
	// permission.evaluate (Tool only), and shell.before.
	Tool   string
	CallID string
	// Input holds the call's arguments (tool.before, tool.after). A
	// tool.before handler may replace it; the new input is validated again.
	Input json.RawMessage
	// Output is the result text of tool.after.
	Output *string
	// Metadata is the result metadata of tool.after; handlers may edit it.
	Metadata map[string]any
	// Target is the path, command or URL a permission check decides.
	Target string
	// Effect is the effect of permission.evaluate: allow, ask or deny.
	Effect  *string
	Prompt  *PromptEdit
	Retry   *RetryEdit
	Idle    *IdleEdit
	Shell   *ShellEdit
	Context *ContextEdit
}

// ContextEdit is the editable part of a context event.
type ContextEdit struct {
	// Model is the provider/model of the request; it is informational.
	Model string
	// System holds the system blocks in order.
	System []string
	// Tools lists the tools on offer in order.
	Tools []ContextTool
}

// ContextTool is one tool of a context event.
type ContextTool struct {
	Name        string
	Description string
	// Remove takes the tool off this request.
	Remove bool
}

// PromptEdit is the editable part of a prompt event.
type PromptEdit struct {
	Text string
	// Delivery is "steer" or "queue".
	Delivery string
}

// RetryEdit is the editable part of a retry event.
type RetryEdit struct {
	// Attempt counts the failed attempts of the step so far, from 1.
	Attempt int
	// Err is the error of the failed attempt.
	Err error
	// Delay is the wait before the next attempt; a negative value counts as 0.
	Delay time.Duration
	// Cancel stops retrying; the step fails with Err.
	Cancel bool
}

// IdlePrompt is a prompt a session.idle handler adds to the Inbox.
type IdlePrompt struct {
	Text string
	// Delivery is "steer" or "queue"; empty means steer.
	Delivery string
}

// IdleEdit is the editable part of a session.idle event.
type IdleEdit struct {
	// Outcome is how the last turn ended: completed, aborted or failed.
	Outcome string
	// Add holds prompts to store before the session goes idle. After a
	// completed turn the first one starts the next turn; after an aborted or
	// failed turn they wait like any parked item.
	Add []IdlePrompt
}

// ShellEdit is the editable part of a shell.before event.
type ShellEdit struct {
	// Command is the command line; it is informational.
	Command string
	// Dir is the working folder; it must exist.
	Dir string
	// Env holds the variables added to the inherited environment. Handlers
	// may set, change or delete entries.
	Env map[string]string
}

// Handler runs at one point. Its error rejects the call at tool.before and
// is logged and ignored everywhere else.
type Handler func(ctx context.Context, ev *Event) error
