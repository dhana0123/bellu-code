package google

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func TestUserImageAndThoughtsTokens(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":5,"thoughtsTokenCount":6}}`+"\n\n")
	}))
	defer srv.Close()
	p := New(Config{BaseURL: srv.URL, APIKey: func() string { return "k" }})
	var fin provider.Finish
	for part, err := range p.Stream(context.Background(), provider.Request{Model: "gemini-3-pro", Messages: []provider.Message{{
		Role: provider.RoleUser, Text: "look", Images: []provider.Image{{MediaType: "image/png", Data: []byte("abc")}},
	}}}) {
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := part.(provider.Finish); ok {
			fin = f
		}
	}
	parts := body["contents"].([]any)[0].(map[string]any)["parts"].([]any)
	inl := parts[0].(map[string]any)["inlineData"].(map[string]any)
	if inl["mimeType"] != "image/png" || inl["data"] != "YWJj" {
		t.Fatalf("inlineData: %v", parts[0])
	}
	if fin.ReasoningTokens != 6 || fin.OutputTokens != 11 {
		t.Fatalf("finish %+v", fin)
	}
}
