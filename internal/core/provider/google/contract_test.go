package google

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func stream(t *testing.T, status int, body string) ([]provider.Part, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != 200 {
			w.WriteHeader(status)
		}
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	var parts []provider.Part
	for part, err := range New(Config{BaseURL: srv.URL}).Stream(t.Context(), provider.Request{Model: "m"}) {
		if err != nil {
			return parts, err
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func TestToolChoiceNoneKeepsTools(t *testing.T) {
	tools := []provider.ToolSpec{{Name: "read"}}
	b := New(Config{}).buildBody(provider.Request{Model: "m", Tools: tools, ToolChoice: provider.ToolChoiceNone})
	tc, _ := b["toolConfig"].(map[string]any)
	fc, _ := tc["functionCallingConfig"].(map[string]any)
	if fc["mode"] != "NONE" || b["tools"] == nil {
		t.Fatalf("body = %v", b)
	}
	if b := New(Config{}).buildBody(provider.Request{Model: "m", Tools: tools}); b["toolConfig"] != nil {
		t.Fatalf("auto must send no toolConfig: %v", b["toolConfig"])
	}
}

func TestTooLongIsContextOverflow(t *testing.T) {
	_, err := stream(t, 400, `{"error":{"code":400,"message":"The input token count (1200000) exceeds the maximum number of tokens allowed (1048576).","status":"INVALID_ARGUMENT"}}`)
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindContextOverflow || pe.Retryable {
		t.Fatalf("http: %#v", err)
	}
	_, err = stream(t, 200, "data: {\"error\":{\"message\":\"The input token count (9) exceeds the maximum number of tokens allowed (8).\"}}\n\n")
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindContextOverflow {
		t.Fatalf("stream: %#v", err)
	}
}

func TestUnknownFinishReason(t *testing.T) {
	for fr, want := range map[string]provider.FinishReason{
		"STOP": provider.FinishStop, "MAX_TOKENS": provider.FinishLength, "SAFETY": provider.FinishError,
		"OTHER": provider.FinishUnknown, "BRAND_NEW_REASON": provider.FinishUnknown,
	} {
		parts, err := stream(t, 200, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"x\"}]},\"finishReason\":\""+fr+"\"}]}\n\n")
		if err != nil {
			t.Fatalf("%s: %v", fr, err)
		}
		if f := parts[len(parts)-1].(provider.Finish); f.Reason != want {
			t.Errorf("%s: %s, want %s", fr, f.Reason, want)
		}
	}
}
