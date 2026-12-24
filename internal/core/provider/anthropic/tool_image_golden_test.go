package anthropic

import (
	"encoding/json"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func toolImageRequest(model string) provider.Request {
	return provider.Request{
		Model: model,
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "read it"},
			{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "call_1", Name: "read", Arguments: []byte(`{"path":"a.png"}`)}}},
			{Role: provider.RoleToolResult, ToolCallID: "call_1", Text: "Image read successfully",
				ToolImages: []provider.Image{{MediaType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}}}},
			{Role: provider.RoleUser, Text: "what is it?"},
		},
	}
}

// TestToolImageGolden pins the wire form of a tool result image.
//
// **Validates: Requirements 6.2-6.6**
func TestToolImageGolden(t *testing.T) {
	p := New(Config{})
	got, err := json.MarshalIndent(p.buildBody(toolImageRequest("claude-sonnet-4-5")), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "tool_image", got)
}
