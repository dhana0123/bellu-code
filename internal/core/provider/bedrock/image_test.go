package bedrock

import (
	"encoding/base64"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func TestUserImageBlock(t *testing.T) {
	var body map[string]any
	p := serve(t, []ev{
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":0,"delta":{"text":"ok"}}`},
		{kind: "contentBlockStop", payload: `{"contentBlockIndex":0}`},
		{kind: "messageStop", payload: `{"stopReason":"end_turn"}`},
		{kind: "metadata", payload: `{"usage":{"inputTokens":1,"outputTokens":2,"totalTokens":3}}`},
	}, 0, "", nil, &body)
	parts, err := collect(t, p, provider.Request{Model: "anthropic.claude-3-haiku", Messages: []provider.Message{{
		Role: provider.RoleUser, Text: "look", Images: []provider.Image{{MediaType: "image/png", Data: []byte("abc")}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	content := body["messages"].([]any)[0].(map[string]any)["content"].([]any)
	img := content[0].(map[string]any)["image"].(map[string]any)
	src := img["source"].(map[string]any)
	if img["format"] != "png" || src["bytes"] != base64.StdEncoding.EncodeToString([]byte("abc")) {
		t.Fatalf("image block: %v", img)
	}
	if f := parts[len(parts)-1].(provider.Finish); f.ReasoningTokens != 0 {
		t.Fatalf("finish %+v", f)
	}
}
