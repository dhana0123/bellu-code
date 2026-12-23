package anthropic

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// replayReq is a tool loop whose assistant turn carries signed, unsigned and
// redacted thinking interleaved with text and a tool call.
func replayReq(effort provider.Effort, maxOut int) provider.Request {
	call := provider.ToolCall{ID: "call_1", Name: "read", Arguments: []byte(`{"path":"a"}`)}
	return provider.Request{
		Model: "claude-sonnet-4-5", MaxOut: maxOut, Reasoning: effort,
		Cache: provider.CachePlan{Key: "ses_1", TailMsgs: 2},
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "hi"},
			{Role: provider.RoleAssistant, Text: "look", ToolCalls: []provider.ToolCall{call}, Blocks: []provider.Block{
				{Kind: provider.BlockThinking, Text: "plan ✓", Signature: "c2ln"},
				{Kind: provider.BlockText, Text: "look"},
				{Kind: provider.BlockThinking, Text: "unsigned"},
				{Kind: provider.BlockRedacted, Data: "UkVE"},
				{Kind: provider.BlockToolUse, Call: &call},
				{Kind: provider.BlockThinking, Text: "after", Signature: "c2ln2"},
			}},
			{Role: provider.RoleToolResult, ToolCallID: "call_1", Text: "ok"},
		},
	}
}

func assistantContent(t *testing.T, body map[string]any) []any {
	t.Helper()
	raw, _ := json.Marshal(body["messages"])
	var msgs []map[string]any
	if err := json.Unmarshal(raw, &msgs); err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m["role"] == "assistant" {
			return m["content"].([]any)
		}
	}
	return nil
}

func TestReplayBlocksWithThinking(t *testing.T) {
	c := assistantContent(t, New(Config{}).buildBody(replayReq(provider.EffortHigh, 32000)))
	var got []string
	for _, b := range c {
		m := b.(map[string]any)
		got = append(got, m["type"].(string))
		_, cached := m["cache_control"]
		switch m["type"] {
		case "thinking":
			if cached {
				t.Errorf("thinking block has cache_control: %v", m)
			}
		case "tool_use":
			if !cached {
				t.Errorf("last non-thinking block lacks cache_control: %v", m)
			}
		}
	}
	want := []string{"thinking", "text", "redacted_thinking", "tool_use", "thinking"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("types = %v, want %v", got, want)
	}
	first := c[0].(map[string]any)
	if first["thinking"] != "plan ✓" || first["signature"] != "c2ln" {
		t.Errorf("thinking = %v", first)
	}
	if r := c[2].(map[string]any); r["data"] != "UkVE" {
		t.Errorf("redacted = %v", r)
	}
}

// Without thinking (effort off, or max_tokens leaving no budget) the body
// equals the body built without Blocks (Req 6.6).
func TestReplayBlocksNeedThinking(t *testing.T) {
	p := New(Config{Options: map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": 2000}}})
	for _, req := range []provider.Request{replayReq(provider.EffortOff, 32000), replayReq(provider.EffortHigh, 1024), replayReq("", 32000)} {
		blank := req
		blank.Messages = append([]provider.Message(nil), req.Messages...)
		blank.Messages[1].Blocks = nil
		got, want := p.buildBody(req), p.buildBody(blank)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("effort %q max %d: body changed by Blocks:\n%v\n%v", req.Reasoning, req.MaxOut, got, want)
		}
	}
}

// A message whose Blocks hold only reasoning is dropped whole (Req 6.8).
func TestReplayReasoningOnlyMessageDropped(t *testing.T) {
	req := provider.Request{Model: "m", Reasoning: provider.EffortLow, Messages: []provider.Message{
		{Role: provider.RoleUser, Text: "hi"},
		{Role: provider.RoleAssistant, Blocks: []provider.Block{{Kind: provider.BlockThinking, Text: "t", Signature: "s"}}},
	}}
	if c := assistantContent(t, New(Config{}).buildBody(req)); c != nil {
		t.Errorf("assistant content = %v, want message dropped", c)
	}
}
