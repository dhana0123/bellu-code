package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// sanitize keeps the characters model APIs accept in tool names.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			return r
		}
		return '_'
	}, s)
}

// ToolName is the name the model sees for a server's tool.
func ToolName(server, name string) string { return sanitize(server) + "_" + sanitize(name) }

// mcpTool adapts one MCP tool to tool.Tool.
type mcpTool struct {
	name    string
	remote  string
	desc    string
	schema  *jsonschema.Schema
	session *sdk.ClientSession
	timeout time.Duration
}

func newMCPTool(server string, t *sdk.Tool, s *sdk.ClientSession, timeout time.Duration) *mcpTool {
	return &mcpTool{
		name:    ToolName(server, t.Name),
		remote:  t.Name,
		desc:    t.Description,
		schema:  toSchema(t.InputSchema),
		session: s,
		timeout: timeout,
	}
}

// toSchema converts the server's schema; anything unusable becomes a plain
// object schema so the tool can still be offered.
func toSchema(v any) *jsonschema.Schema {
	fallback := &jsonschema.Schema{Type: "object"}
	if v == nil {
		return fallback
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fallback
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		return fallback
	}
	if s.Type == "" && s.Types == nil {
		s.Type = "object"
	}
	return &s
}

// dedupe drops tools whose sanitized name repeats an earlier one.
func dedupe(in []tool.Tool) []tool.Tool {
	seen := map[string]bool{}
	out := in[:0]
	for _, t := range in {
		if !seen[t.Name()] {
			seen[t.Name()] = true
			out = append(out, t)
		}
	}
	return out
}

func (t *mcpTool) Name() string                    { return t.name }
func (t *mcpTool) Description() string             { return t.desc }
func (t *mcpTool) InputSchema() *jsonschema.Schema { return t.schema }

// Target is the prefixed tool name, so permission rules match on it.
func (t *mcpTool) Target(json.RawMessage) (tool.Target, error) {
	return tool.Target{Kind: tool.TargetName, Value: t.name}, nil
}

func (t *mcpTool) Run(ctx context.Context, call tool.Call) (tool.Result, error) {
	var args map[string]any
	if len(call.Input) > 0 {
		if err := json.Unmarshal(call.Input, &args); err != nil {
			return tool.ErrorResult("arguments are not a JSON object: %v", err), nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	res, err := t.session.CallTool(ctx, &sdk.CallToolParams{Name: t.remote, Arguments: args})
	if err != nil {
		return tool.Result{}, err
	}
	var parts []string
	for _, c := range res.Content {
		switch v := c.(type) {
		case *sdk.TextContent:
			parts = append(parts, v.Text)
		case *sdk.ImageContent:
			parts = append(parts, "[image "+v.MIMEType+"]")
		case *sdk.AudioContent:
			parts = append(parts, "[audio "+v.MIMEType+"]")
		default:
			if b, err := json.Marshal(c); err == nil {
				parts = append(parts, string(b))
			}
		}
	}
	return tool.Result{Text: strings.Join(parts, "\n"), IsError: res.IsError}, nil
}
