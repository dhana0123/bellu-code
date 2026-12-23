package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/format"
	"github.com/dhana0123/bellu-code/internal/core/hook"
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
	// while the permission request was pending. The turn ends after it. It is
	// the same value as tool.ErrDeclined, so a tool that the user turns down
	// (a dismissed question) ends the turn the same way.
	ErrRejected = tool.ErrDeclined
)

// CorrectedError is a reject that carries the user's feedback. The model
// sees the feedback as the call's error result and the turn continues.
type CorrectedError struct{ Feedback string }

func (e *CorrectedError) Error() string {
	return "The user rejected this call and wrote: " + e.Feedback
}

// CallScope tells a Toolbox which session a call belongs to and which agent
// rules apply. The turn adds it to the context of every tool call.
type CallScope struct {
	SessionID string
	ProjectID string
	// Agent is the selected agent's name, passed to hooks.
	Agent string
	// Permissions holds the selected agent's rules.
	Permissions config.Permissions
	// Directory is the working folder of a session switched to a git
	// worktree; empty means the project folder.
	Directory string
	// Unattended calls run with no user to ask (schedule conditions):
	// where the rules say ask, a call runs only when its permission key is
	// in Approved (approved when the schedule was made), else it is
	// rejected. Deny rules always apply.
	Unattended bool
	Approved   []string
	// Model is the "provider/model" of the step that made the call and
	// Reasoning the effort sent on it; a subagent launch reads them.
	Model     string
	Reasoning provider.Effort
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
	// Output returns the limits for the text a tool returns; output over a
	// limit is cut and saved in full. It is read on every call, so config
	// changes apply to the next call. Nil passes every output unchanged.
	Output func() tool.Spill
	// Format returns the formatter runner applied to the files that a
	// successful write, edit or patch changed. Formatting never changes the
	// tool result. Nil, or a nil runner, formats nothing.
	Format func() *format.Runner
	// Hooks fires tool.before before every call and tool.after after every
	// successful one. Nil fires nothing.
	Hooks *hook.Runner
	// PathsFor returns the path rules of a session folder other than the
	// project folder (a git worktree). Tools with file paths then work in
	// that folder. Nil keeps every call in the project folder.
	PathsFor func(dir string) (*tool.Paths, error)
	// Wrapped returns the tools only codemode programs call. Run finds them
	// like any other tool, but Specs does not offer them to the model. It is
	// read on every call; nil wraps nothing.
	Wrapped func() []tool.Tool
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

func (b *Toolbox) wrapped() []tool.Tool {
	if b.Wrapped == nil {
		return nil
	}
	return b.Wrapped()
}

// ToolNamer is implemented by executors that can list their tool names
// without building descriptions or schemas.
type ToolNamer interface {
	// Names lists the names of the tools Specs would return, in the same order.
	Names() []string
}

// Names lists the offered tools' names. Unlike Specs it never calls a tool's
// Description, so code that a description calls (the subagent list) can ask
// which tools are on offer without recursing into Specs.
func (b *Toolbox) Names() []string {
	ts := b.tools()
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		if o, ok := t.(tool.Offerer); ok && !o.Offered() {
			continue
		}
		out = append(out, t.Name())
	}
	return out
}

// Specs lists the tools with their input schemas. A tool that reports it is
// not offered now (codemode without wrapped tools) is left out.
func (b *Toolbox) Specs() []provider.ToolSpec {
	ts := b.tools()
	out := make([]provider.ToolSpec, 0, len(ts))
	for _, t := range ts {
		if o, ok := t.(tool.Offerer); ok && !o.Offered() {
			continue
		}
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
func (b *Toolbox) Run(ctx context.Context, call provider.ToolCall, progress func(map[string]any)) (ToolOutput, error) {
	var t tool.Tool
	for _, c := range b.tools() {
		if c.Name() == call.Name {
			t = c
			break
		}
	}
	if t == nil {
		for _, c := range b.wrapped() {
			if c.Name() == call.Name {
				t = c
				break
			}
		}
	}
	if t == nil {
		return ToolOutput{}, fmt.Errorf("unknown tool: %s", call.Name)
	}
	input := json.RawMessage(call.Arguments)
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	scope := ScopeFrom(ctx)
	if scope.Directory != "" && b.PathsFor != nil {
		if r, ok := t.(tool.Rooted); ok {
			p, err := b.PathsFor(scope.Directory)
			if err != nil {
				return ToolOutput{}, fmt.Errorf("session folder %s: %v", scope.Directory, err)
			}
			t = r.WithPaths(p)
		}
	}
	// A tool.before error rejects the call; its text is the result.
	before := hook.Event{Point: hook.ToolBefore, SessionID: scope.SessionID, Agent: scope.Agent,
		Tool: t.Name(), CallID: call.ID, Input: input}
	if err := b.Hooks.Fire(ctx, &before); err != nil {
		return ToolOutput{}, err
	}
	if len(before.Input) > 0 {
		input = before.Input
	}
	if err := tool.ValidateInput(t, input); err != nil {
		return ToolOutput{}, fmt.Errorf("invalid arguments for %s: %v", t.Name(), err)
	}
	target, err := t.Target(input)
	if err != nil {
		return ToolOutput{}, err
	}
	if b.Permissions == nil {
		return ToolOutput{}, ErrDenied
	}
	check := permission.Check{
		SessionID: scope.SessionID,
		ProjectID: scope.ProjectID,
		Tool:      tool.PermissionKey(t),
		Target:    target.Value,
		Command:   target.Kind == tool.TargetCommand,
		Outside:   target.Outside,
		Agent:     scope.Permissions,
	}
	// A named target (an agent of the subagent tool, a skill) is what
	// allow-always saves.
	if target.Kind == tool.TargetName && target.Value != "" {
		check.Save = []string{target.Value}
	}
	check.NoAsk = scope.Unattended
	v := b.Permissions.CheckVerdict(ctx, check)
	if v.Unasked && slices.Contains(scope.Approved, check.Tool) {
		v = permission.Verdict{Decision: permission.Allowed}
	}
	switch v.Decision {
	case permission.Denied:
		return ToolOutput{}, ErrDenied
	case permission.Rejected:
		if v.Feedback != "" && ctx.Err() == nil {
			return ToolOutput{}, &CorrectedError{Feedback: v.Feedback}
		}
		return ToolOutput{}, ErrRejected
	}
	res, err := tool.Invoke(ctx, t, tool.Call{ID: call.ID, SessionID: scope.SessionID, Input: input, Progress: progress})
	if err != nil {
		return ToolOutput{Metadata: res.Metadata}, err
	}
	if res.IsError {
		text, spill := b.fit(call.ID, res.Text)
		return ToolOutput{Metadata: res.Metadata, Spill: spill}, errors.New(text)
	}
	b.format(ctx, t.Name(), target, res.Metadata)
	if b.Hooks.Has(hook.ToolAfter) {
		out := res.Text
		after := hook.Event{Point: hook.ToolAfter, SessionID: scope.SessionID, Agent: scope.Agent,
			Tool: t.Name(), CallID: call.ID, Input: input, Output: &out, Metadata: res.Metadata}
		_ = b.Hooks.Fire(ctx, &after) // errors are logged; the result stands
		res.Text, res.Metadata = out, after.Metadata
	}
	text, spill := b.fit(call.ID, res.Text)
	return ToolOutput{Text: text, Metadata: res.Metadata, Spill: spill}, nil
}

// format runs the formatters on the files a successful write, edit or patch
// changed. Deleted files of a patch are skipped.
func (b *Toolbox) format(ctx context.Context, name string, target tool.Target, meta map[string]any) {
	if b.Format == nil {
		return
	}
	var files []string
	switch name {
	case "write", "edit":
		if target.Kind == tool.TargetPath {
			files = []string{target.Value}
		}
	case "patch":
		files = patchedFiles(meta)
	default:
		return
	}
	r := b.Format()
	if r == nil {
		return
	}
	if dir := ScopeFrom(ctx).Directory; dir != "" {
		// A worktree session formats in its own folder.
		c := *r
		c.Root = dir
		r = &c
	}
	for _, f := range files {
		r.Format(ctx, f)
	}
}

// patchedFiles returns the added and updated files listed in the metadata of
// a patch result. Paths inside the project are relative to its root.
func patchedFiles(meta map[string]any) []string {
	var out []string
	add := func(kind, file string) {
		if kind != "delete" && file != "" {
			out = append(out, file)
		}
	}
	switch fs := meta["files"].(type) {
	case []map[string]string:
		for _, f := range fs {
			add(f["type"], f["file"])
		}
	case []any: // after a JSON round trip
		for _, v := range fs {
			if m, ok := v.(map[string]any); ok {
				kind, _ := m["type"].(string)
				file, _ := m["file"].(string)
				add(kind, file)
			}
		}
	}
	return out
}

// fit applies the output limits of b.Output to one result text.
func (b *Toolbox) fit(callID, text string) (string, map[string]any) {
	if b.Output == nil {
		return text, nil
	}
	out, file, _ := b.Output().Cut(callID, text) // a failed save is told in the notice
	if file == nil {
		return out, nil
	}
	return out, file.Map()
}
