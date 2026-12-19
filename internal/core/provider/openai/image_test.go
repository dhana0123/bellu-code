package openai_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
)

func TestUserImageAndReasoningTokens(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		sse(w, `{"type":"response.completed","response":{"output":[],"usage":{"input_tokens":10,"output_tokens":20,"output_tokens_details":{"reasoning_tokens":12}}}}`)
	}))
	defer srv.Close()
	p := openai.New(openai.Config{BaseURL: srv.URL + "/v1/", APIKey: func() string { return "k" }})
	parts, err := collect(p, provider.Request{Model: "m", Messages: []provider.Message{{
		Role: provider.RoleUser, Text: "look", Images: []provider.Image{{MediaType: "image/png", Data: []byte("abc")}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	content := body["input"].([]any)[0].(map[string]any)["content"].([]any)
	img := content[1].(map[string]any)
	if img["type"] != "input_image" || img["image_url"] != "data:image/png;base64,YWJj" {
		t.Fatalf("image block: %v", img)
	}
	u := parts[0].(provider.Usage)
	f := parts[len(parts)-1].(provider.Finish)
	if u.ReasoningTokens != 12 || f.ReasoningTokens != 12 {
		t.Fatalf("usage %+v finish %+v", u, f)
	}
}
