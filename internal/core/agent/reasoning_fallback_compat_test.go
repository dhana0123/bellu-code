package agent_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

// A reasoning-off fallback turn sent through the real openaicompat provider:
// the rejected request carried reasoning_effort and replayed reasoning_content;
// the redo carries neither (Req 7.5, 8.6, 8.7).
func TestFallbackTurnOmitsReplayOverOpenAICompat(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		mu.Lock()
		bodies = append(bodies, body)
		n := len(bodies)
		mu.Unlock()
		if n == 2 { // second request: the next turn's first attempt
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"reasoning not supported","type":"invalid_request_error"}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			_, _ = io.WriteString(w, "data: "+`{"choices":[{"delta":{"reasoning_content":"thinking"}}]}`+"\n\n")
		}
		_, _ = io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"ok"}}]}`+"\n\n")
		_, _ = io.WriteString(w, "data: "+`{"choices":[{"delta":{},"finish_reason":"stop"}]}`+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := openaicompat.New(openaicompat.Config{
		BaseURL: srv.URL,
		Compat:  openaicompat.Compat{ReasoningField: "reasoning_content"},
		Options: map[string]any{},
	})
	maxRetries := 0
	r, _, _, _ := setup(t, p, func(d *agent.Deps) { d.MaxRetries = &maxRetries })
	run := func() {
		if _, err := r.Start(context.Background(), effortPrompt(provider.EffortHigh, true)); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := r.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run()
	run()

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 3 {
		t.Fatalf("requests = %d, want 3", len(bodies))
	}
	hasReplay := func(body map[string]any) bool {
		for _, m := range body["messages"].([]any) {
			if _, ok := m.(map[string]any)["reasoning_content"]; ok {
				return true
			}
		}
		return false
	}
	if !hasReplay(bodies[1]) {
		t.Fatalf("rejected request should replay reasoning_content: %v", bodies[1]["messages"])
	}
	if _, ok := bodies[2]["reasoning_effort"]; ok {
		t.Fatalf("redo sent reasoning_effort: %v", bodies[2])
	}
	if hasReplay(bodies[2]) || strings.Contains(mustJSON(bodies[2]), "reasoning_content") {
		t.Fatalf("redo replayed reasoning: %v", bodies[2]["messages"])
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
