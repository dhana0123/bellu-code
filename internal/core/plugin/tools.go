package plugin

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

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

// ToolName is the name the model sees for a plugin's tool.
func ToolName(plugin, name string) string { return sanitize(plugin) + "_" + sanitize(name) }

type pluginTool struct {
	name, remote, desc string
	schema             *jsonschema.Schema
	conn               *conn
	timeout            time.Duration
}

func newPluginTool(plugin string, spec ToolSpec, c *conn, timeout time.Duration) *pluginTool {
	s := spec.InputSchema
	if s == nil || (s.Type == "" && s.Types == nil) {
		s = &jsonschema.Schema{Type: "object"}
	}
	return &pluginTool{name: ToolName(plugin, spec.Name), remote: spec.Name, desc: spec.Description, schema: s, conn: c, timeout: timeout}
}

func (t *pluginTool) Name() string                    { return t.name }
func (t *pluginTool) Description() string             { return t.desc }
func (t *pluginTool) InputSchema() *jsonschema.Schema { return t.schema }

// Target is the prefixed tool name, so permission rules match on it.
func (t *pluginTool) Target(json.RawMessage) (tool.Target, error) {
	return tool.Target{Kind: tool.TargetName, Value: t.name}, nil
}

func (t *pluginTool) Run(ctx context.Context, call tool.Call) (tool.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	input := call.Input
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	var res ToolCallResult
	err := t.conn.Call(ctx, "tool/call", ToolCallParams{Tool: t.remote, Input: input, SessionID: call.SessionID, CallID: call.ID}, &res)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return tool.ErrorResult("the plugin did not answer within %s", t.timeout), nil
		}
		return tool.Result{}, err
	}
	return tool.Result{Text: res.Text, IsError: res.IsError, Metadata: res.Metadata}, nil
}
