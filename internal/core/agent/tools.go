package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// Errors a Toolbox returns for calls the permission check stopped. Their
// texts are the tool results the model sees.
var (
	// ErrDenied means a deny rule in the config forbids the call.
	ErrDenied = errors.New("denied by configuration")
	// ErrRejected means the user rejected the call, or the turn was aborted
	// while the permission request was pending. The turn ends after it.
	ErrRejected = errors.New("rejected by user")
)

// CallScope tells a Toolbox which session a call belongs to and which agent
// rules apply. The turn adds it to the context of every tool call.
type CallScope struct {
	SessionID string
	ProjectID string
	// Permissions holds the selected agent's rules.
	Permissions config.Permissions
}

type scopeKey struct{}

// WithCallScope returns a context that carries s.
func WithCallScope(ctx context.Context, s CallScope) context.Context {
	return context.WithValue(ctx, scopeKey{}, s)
}

// ScopeFrom returns the CallScope of ctx, or the zero value.
func ScopeFrom(ctx context.Context) CallScope {
	s, _ := ctx.Value(scopeKey{}).(CallScope)
	return s
}

// Toolbox is the ToolExecutor that runs tool.Tool values behind the
// permission manager. Built-in tools and MCP tools take the same path: validate
// the arguments, resolve the target, check permission, then run.
type Toolbox struct {
	// Source returns the tools on offer. It is read on every call, so tools of
	// MCP servers that connect later are picked up.
	Source func() []tool.Tool
	// Permissions decides every call. A nil manager denies every call.
	Permissions *permission.Manager
}

var _ ToolExecutor = (*Toolbox)(nil)

// NewToolbox returns a Toolbox over a fixed tool list.
func NewToolbox(pm *permission.Manager, tools ...tool.Tool) *Toolbox {
	return &Toolbox{Source: func() []tool.Tool { return tools }, Permissions: pm}
}

func (b *Toolbox) tools() []tool.Tool {
	if b.Source == nil {
		return nil
	}
	return b.Source()
}

// Specs lists the tools with their input schemas.
func (b *Toolbox) Specs() []provider.ToolSpec {
	ts := b.tools()
	out := make([]provider.ToolSpec, 0, len(ts))
	for _, t := range ts {
		out = append(out, provider.ToolSpec{Name: t.Name(), Description: t.Description(), Schema: schemaMap(t)})
	}
	return out
}

func schemaMap(t tool.Tool) map[string]any {
	fallback := map[string]any{"type": "object", "properties": map[string]any{}}
	s := t.InputSchema()
	if s == nil {
		return fallback
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return fallback
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return fallback
	}
	return m
}

// Run runs one call. It returns ErrDenied or ErrRejected when permission
// stops the call, and an error carrying the failure text when the tool fails
// or the arguments do not match its schema.
func (b *Toolbox) Run(ctx context.Context, call provider.ToolCall) (string, error) {
	var t tool.Tool
	for _, c := range b.tools() {
		if c.Name() == call.Name {
			t = c
			break
		}
	}
	if t == nil {
		return "", fmt.Errorf("unknown tool: %s", call.Name)
	}
	input := json.RawMessage(call.Arguments)
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	if err := tool.ValidateInput(t, input); err != nil {
		return "", fmt.Errorf("invalid arguments for %s: %v", t.Name(), err)
	}
	target, err := t.Target(input)
	if err != nil {
		return "", err
	}
	scope := ScopeFrom(ctx)
	if b.Permissions == nil {
		return "", ErrDenied
	}
	switch b.Permissions.Check(ctx, permission.Check{
		SessionID: scope.SessionID,
		ProjectID: scope.ProjectID,
		Tool:      t.Name(),
		Target:    target.Value,
		Command:   target.Kind == tool.TargetCommand,
		Outside:   target.Outside,
		Agent:     scope.Permissions,
	}) {
	case permission.Denied:
		return "", ErrDenied
	case permission.Rejected:
		return "", ErrRejected
	}
	res, err := tool.Invoke(ctx, t, tool.Call{ID: call.ID, SessionID: scope.SessionID, Input: input})
	if err != nil {
		return "", err
	}
	if res.IsError {
		return "", errors.New(res.Text)
	}
	return res.Text, nil
}
