package openaicompat_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

func TestUserImageAndReasoningTokens(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		sse(w,
			`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":30,"completion_tokens_details":{"reasoning_tokens":9}}}`,
			`[DONE]`)
	}))
	defer srv.Close()
	p := openaicompat.New(openaicompat.Config{BaseURL: srv.URL + "/v1/", APIKey: func() string { return "k" }})
	parts, err := collect(t, p, provider.Request{Model: "m", Messages: []provider.Message{{
		Role: provider.RoleUser, Text: "look", Images: []provider.Image{{MediaType: "image/jpeg", Data: []byte("abc")}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	content := body["messages"].([]any)[0].(map[string]any)["content"].([]any)
	img := content[1].(map[string]any)
	url := img["image_url"].(map[string]any)["url"]
	if img["type"] != "image_url" || url != "data:image/jpeg;base64,YWJj" {
		t.Fatalf("image block: %v", img)
	}
	f := parts[len(parts)-1].(provider.Finish)
	if f.ReasoningTokens != 9 {
		t.Fatalf("finish %+v", f)
	}
}
