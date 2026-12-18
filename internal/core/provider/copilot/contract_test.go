package copilot

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Copilot speaks the chat completions format, so it inherits the tool
// choice, overflow and finish mapping of that adapter.
func TestContractThroughCopilot(t *testing.T) {
	var body map[string]any
	reply := "data: {\"choices\":[{\"delta\":{\"content\":\"x\"},\"finish_reason\":\"brand_new_reason\"}]}\n\ndata: [DONE]\n\n"
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		if status != 200 {
			w.WriteHeader(status)
		}
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	p := New(Config{Store: storeWith(t, map[string]string{MetaAPIEndpoint: srv.URL})})
	req := provider.Request{
		Model:      "gpt-4o",
		Messages:   []provider.Message{{Role: provider.RoleUser, Text: "q"}},
		Tools:      []provider.ToolSpec{{Name: "read"}},
		ToolChoice: provider.ToolChoiceNone,
	}
	run := func() ([]provider.Part, error) {
		var parts []provider.Part
		for part, err := range p.Stream(t.Context(), req) {
			if err != nil {
				return parts, err
			}
			parts = append(parts, part)
		}
		return parts, nil
	}

	parts, err := run()
	if err != nil {
		t.Fatal(err)
	}
	if f := parts[len(parts)-1].(provider.Finish); f.Reason != provider.FinishUnknown {
		t.Errorf("finish = %s", f.Reason)
	}
	if body["tool_choice"] != "none" || body["tools"] == nil {
		t.Errorf("body = %v", body)
	}

	status, reply = 400, `{"error":{"message":"prompt token count of 130000 exceeds the limit of 128000"}}`
	_, err = run()
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindContextOverflow || pe.Retryable {
		t.Fatalf("overflow: %#v", err)
	}
}
