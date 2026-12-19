package anthropic

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func TestUserImageBlock(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sseText)
	}))
	defer srv.Close()
	p := New(Config{BaseURL: srv.URL, APIKey: func() string { return "k" }})
	_, err := collect(t, p, provider.Request{Model: "m", Messages: []provider.Message{{
		Role: provider.RoleUser, Text: "look", Images: []provider.Image{{MediaType: "image/png", Data: []byte("abc")}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	msgs := body["messages"].([]any)
	content := msgs[0].(map[string]any)["content"].([]any)
	img := content[0].(map[string]any)
	src := img["source"].(map[string]any)
	if img["type"] != "image" || src["type"] != "base64" || src["media_type"] != "image/png" || src["data"] != "YWJj" {
		t.Fatalf("image block: %v", img)
	}
	if content[1].(map[string]any)["text"] != "look" {
		t.Fatalf("text block: %v", content[1])
	}
}
