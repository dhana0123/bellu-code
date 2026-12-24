package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/codemode"
	"github.com/google/jsonschema-go/jsonschema"
)

// CodemodeName is the tool name the model calls.
const CodemodeName = "codemode"

// WrappedTool describes a tool a codemode program may call.
type WrappedTool struct {
	Name        string
	Description string
	Schema      *jsonschema.Schema
}

// CodemodeRunner runs codemode programs. The agent package implements it on
// top of the Toolbox, so every wrapped call takes the normal permission,
// hook and output path.
type CodemodeRunner interface {
	// Wrapped lists the tools a program may call now.
	Wrapped() []WrappedTool
	RunCodemode(ctx context.Context, call Call, code string) (codemode.Result, error)
}

// Codemode runs a JavaScript program that calls the wrapped tools and
// returns only its result.
type Codemode struct {
	runner CodemodeRunner
}

var _ PermissionKeyer = (*Codemode)(nil)

// NewCodemode builds the codemode tool on a runner.
func NewCodemode(r CodemodeRunner) *Codemode { return &Codemode{runner: r} }

func (*Codemode) Name() string { return CodemodeName }

// Offered reports whether any tool is wrapped: without one there is nothing
// for a program to call.
func (c *Codemode) Offered() bool { return c.runner != nil && len(c.runner.Wrapped()) > 0 }

// PermissionKey is the key codemode calls are checked under. Each tool call
// the program makes is checked again under that tool's own key.
func (*Codemode) PermissionKey() string { return CodemodeName }

func (c *Codemode) Description() string {
	var b strings.Builder
	b.WriteString("Run a short JavaScript program that calls tools and returns only its result. ")
	b.WriteString("Use it to chain several tool calls, loop over results or filter large outputs without sending every step back.\n")
	b.WriteString("- Call tools as `await tools.<name>(input)`; use `tools[\"name-with-dashes\"](input)` for names that are not identifiers. ")
	b.WriteString("A tool returns its text, or the parsed value when the text is a JSON object or array. A failed call throws.\n")
	b.WriteString("- `return` a value, or end with an expression; the value is sent back as JSON. `console.log` output is sent back too.\n")
	b.WriteString("- There is no require, import, timers, fetch, filesystem or process access: only `tools`.\n")
	b.WriteString(fmt.Sprintf("- Limits: %s, %d tool calls, %d KiB of output.\n",
		codemode.DefaultTimeout, codemode.DefaultMaxToolCalls, codemode.DefaultMaxOutputBytes/1024))
	if c.runner == nil {
		return b.String()
	}
	wrapped := c.runner.Wrapped()
	if len(wrapped) == 0 {
		b.WriteString("\nNo tools are available to programs right now.")
		return b.String()
	}
	sort.Slice(wrapped, func(i, j int) bool { return wrapped[i].Name < wrapped[j].Name })
	b.WriteString("\nTools available to programs:\n")
	for _, w := range wrapped {
		fmt.Fprintf(&b, "- %s(%s)", accessor(w.Name), inputSummary(w.Schema))
		if d := firstLine(w.Description); d != "" {
			b.WriteString(": " + d)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// accessor is how a program refers to a tool.
func accessor(name string) string {
	for i, r := range name {
		ok := r == '_' || r == '$' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9'
		if !ok {
			return fmt.Sprintf("tools[%q]", name)
		}
	}
	return "tools." + name
}

// inputSummary lists the input fields of a schema, required ones first.
func inputSummary(s *jsonschema.Schema) string {
	if s == nil || len(s.Properties) == 0 {
		return "{}"
	}
	req := map[string]bool{}
	for _, r := range s.Required {
		req[r] = true
	}
	names := make([]string, 0, len(s.Properties))
	for n := range s.Properties {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if req[names[i]] != req[names[j]] {
			return req[names[i]]
		}
		return names[i] < names[j]
	})
	parts := make([]string, 0, len(names))
	for _, n := range names {
		typ := s.Properties[n].Type
		if typ == "" {
			typ = "any"
		}
		opt := "?"
		if req[n] {
			opt = ""
		}
		parts = append(parts, n+opt+": "+typ)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = strings.TrimSpace(s[:157]) + "..."
	}
	return s
}

func (*Codemode) InputSchema() *jsonschema.Schema {
	one := 1
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"code": {Type: "string", MinLength: &one, Description: "The JavaScript program; top-level await is allowed"},
		},
		Required: []string{"code"},
	}
}

// Target is empty: the program itself acts on nothing; each tool call it
// makes is checked on its own.
func (*Codemode) Target(json.RawMessage) (Target, error) { return Target{}, nil }

func (c *Codemode) Run(ctx context.Context, call Call) (Result, error) {
	var in struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if c.runner == nil {
		return ErrorResult("codemode is not available in this session"), nil
	}
	res, err := c.runner.RunCodemode(WithCodeMode(ctx), call, in.Code)
	if err != nil {
		return Result{}, err
	}
	meta := map[string]any{"tool_calls": res.ToolCalls}
	text := FormatCodemode(res)
	if res.Error != nil {
		meta["error"] = res.Error
		return Result{Text: text, IsError: true, Metadata: meta}, nil
	}
	return Result{Text: text, Metadata: meta}, nil
}

// FormatCodemode is the tool result text of a run.
func FormatCodemode(res codemode.Result) string {
	var b strings.Builder
	if res.Error != nil {
		b.WriteString("The program failed: " + res.Error.Error())
	} else {
		b.WriteString("Result:\n")
		b.Write(res.Value)
	}
	if len(res.Console) > 0 {
		b.WriteString("\n\nConsole:\n" + strings.Join(res.Console, "\n"))
	}
	if n := len(res.ToolCalls); n > 0 {
		failed := 0
		for _, c := range res.ToolCalls {
			if c.Status == "error" {
				failed++
			}
		}
		fmt.Fprintf(&b, "\n\n(%d tool calls, %d failed)", n, failed)
	}
	return b.String()
}
