package bedrock

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
)

// budgetInfo describes a Claude model that takes a thinking budget, which is
// what a pre-4.6 Claude on Bedrock offers, so replay tests see thinking sent.
func budgetInfo(model string) *provider.ModelInfo {
	return &provider.ModelInfo{Package: variant.PkgBedrock, ID: model, Reasoning: true,
		Supports: []provider.Support{{Type: provider.SupportBudget}}}
}

func replayReq(model string, effort provider.Effort) provider.Request {
	call := provider.ToolCall{ID: "call_1", Name: "read", Arguments: []byte(`{"path":"a"}`)}
	return provider.Request{
		Model: model, MaxOut: 32000, Reasoning: effort, Info: budgetInfo(model),
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "hi"},
			{Role: provider.RoleAssistant, Text: "look", ToolCalls: []provider.ToolCall{call}, Blocks: []provider.Block{
				{Kind: provider.BlockThinking, Text: "plan ✓", Signature: "c2ln"},
				{Kind: provider.BlockText, Text: "look"},
				{Kind: provider.BlockThinking, Text: "unsigned"},
				{Kind: provider.BlockRedacted, Data: "UkVE"},
				{Kind: provider.BlockRedacted, Data: "not base64!"},
				{Kind: provider.BlockToolUse, Call: &call},
			}},
			{Role: provider.RoleToolResult, ToolCallID: "call_1", Text: "ok"},
		},
	}
}

func assistantOf(t *testing.T, req provider.Request) []types.ContentBlock {
	t.Helper()
	in, err := New(Config{}).buildInput(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range in.Messages {
		if m.Role == types.ConversationRoleAssistant {
			return m.Content
		}
	}
	return nil
}

func TestReplayReasoningContent(t *testing.T) {
	c := assistantOf(t, replayReq("anthropic.claude-sonnet-4-5-v1:0", provider.EffortHigh))
	if len(c) != 4 {
		t.Fatalf("content = %#v, want 4 blocks", c)
	}
	rt, ok := c[0].(*types.ContentBlockMemberReasoningContent)
	if !ok {
		t.Fatalf("block 0 = %#v", c[0])
	}
	txt := rt.Value.(*types.ReasoningContentBlockMemberReasoningText).Value
	if *txt.Text != "plan ✓" || *txt.Signature != "c2ln" {
		t.Errorf("reasoning text = %q %q", *txt.Text, *txt.Signature)
	}
	if _, ok := c[1].(*types.ContentBlockMemberText); !ok {
		t.Errorf("block 1 = %#v, want text", c[1])
	}
	rc, ok := c[2].(*types.ContentBlockMemberReasoningContent)
	if !ok {
		t.Fatalf("block 2 = %#v", c[2])
	}
	if red := rc.Value.(*types.ReasoningContentBlockMemberRedactedContent); !bytes.Equal(red.Value, []byte("RED")) {
		t.Errorf("redacted = %q", red.Value)
	}
	if _, ok := c[3].(*types.ContentBlockMemberToolUse); !ok {
		t.Errorf("block 3 = %#v, want tool use", c[3])
	}
}

// Without an active effort, or for a non-Anthropic model, Blocks change
// nothing (Req 6.6, 6.7).
func TestReplayNeedsAnthropicThinking(t *testing.T) {
	for _, req := range []provider.Request{
		replayReq("anthropic.claude-sonnet-4-5-v1:0", provider.EffortOff),
		replayReq("anthropic.claude-sonnet-5-1-v1:0", ""), // block binding sends thinking by default
		replayReq("amazon.nova-pro-v1:0", provider.EffortHigh),
	} {
		blank := req
		blank.Messages = append([]provider.Message(nil), req.Messages...)
		blank.Messages[1].Blocks = nil
		if got, want := assistantOf(t, req), assistantOf(t, blank); !reflect.DeepEqual(got, want) {
			t.Errorf("%s effort %q: Blocks changed the input", req.Model, req.Reasoning)
		}
	}
}
