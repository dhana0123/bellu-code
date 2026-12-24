package bedrock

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

// **Validates: Requirements 6.3**
func TestToolImageGolden(t *testing.T) {
	stream := []ev{
		{kind: "messageStart", payload: `{"role":"assistant"}`},
		{kind: "messageStop", payload: `{"stopReason":"end_turn"}`},
	}
	for name, model := range map[string]string{
		"tool_image_claude": "anthropic.claude-sonnet-4-5-v1:0",
		"tool_image_hoist":  "meta.llama3-70b-instruct-v1:0",
	} {
		t.Run(name, func(t *testing.T) {
			var body map[string]any
			p := serve(t, stream, 200, "", nil, &body)
			if _, err := collect(t, p, toolImageRequest(model)); err != nil {
				t.Fatal(err)
			}
			got, err := json.MarshalIndent(body, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, name, got)
		})
	}
}
