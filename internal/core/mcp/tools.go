package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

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

// ResourceReadName is the name of the tool that reads an MCP resource.
const ResourceReadName = "mcp_resource_read"

// maxResourceBytes is the most resource text a read returns (200 KiB, as for
// inline attachments).
const maxResourceBytes = 200 * 1024

// resourceReadTool reads a resource of a connected server. It is offered only
// while a connected server lists resources.
type resourceReadTool struct{ m *Manager }

func newResourceReadTool(m *Manager) *resourceReadTool { return &resourceReadTool{m: m} }

func (t *resourceReadTool) Name() string { return ResourceReadName }

func (t *resourceReadTool) Description() string {
	return "Read a resource of a connected MCP server. Input: server (the MCP server name) and uri (the resource URI)."
}

func (t *resourceReadTool) InputSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"server": {Type: "string", Description: "Name of the connected MCP server"},
			"uri":    {Type: "string", Description: "URI of the resource"},
		},
		Required: []string{"server", "uri"},
	}
}

func (t *resourceReadTool) Target(input json.RawMessage) (tool.Target, error) {
	return tool.Target{Kind: tool.TargetName, Value: ResourceReadName}, nil
}

func (t *resourceReadTool) Run(ctx context.Context, call tool.Call) (tool.Result, error) {
	var in struct {
		Server string `json:"server"`
		URI    string `json:"uri"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return tool.ErrorResult("arguments are not a JSON object: %v", err), nil
	}
	if in.Server == "" || in.URI == "" {
		return tool.ErrorResult("server and uri are required"), nil
	}
	text, _, err := t.m.ReadResource(ctx, in.Server, in.URI)
	if err != nil {
		return tool.ErrorResult("%v", err), nil
	}
	return tool.Result{Text: cutResource(text)}, nil
}

// cutResource cuts text at 200 KiB on a character boundary and appends a
// cut notice.
func cutResource(s string) string {
	if len(s) <= maxResourceBytes {
		return s
	}
	n := maxResourceBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + fmt.Sprintf("\n[content cut at 200 KiB; %d bytes omitted]", len(s)-n)
}
