package anthropic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func effortUpdateRequest(model string, efforts ...provider.Effort) provider.Request {
	req := provider.Request{Model: model, Reasoning: efforts[len(efforts)-1]}
	for i, e := range efforts {
		if i > 0 {
			req.Messages = append(req.Messages, provider.Message{Role: provider.RoleAssistant, Text: "answer"})
		}
		req.Messages = append(req.Messages, provider.Message{Role: provider.RoleUser, Text: "question", Effort: e, EffortSet: true})
	}
	return req
}

// TestEffortUpdateGolden pins the bodies of an effort change, no change and a
// model without effort updates.
//
// **Validates: Requirements 8.1-8.5**
func TestEffortUpdateGolden(t *testing.T) {
	cases := map[string]provider.Request{
		"effort_update_changed":     effortUpdateRequest("claude-opus-5", provider.EffortHigh, provider.EffortHigh, provider.EffortLow, provider.EffortMax),
		"effort_update_unchanged":   effortUpdateRequest("claude-opus-5", provider.EffortHigh, provider.EffortHigh),
		"effort_update_unsupported": effortUpdateRequest("claude-opus-4-1", provider.EffortHigh, provider.EffortLow),
	}
	p := New(Config{})
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := json.MarshalIndent(p.buildBody(req), "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, name, got)
		})
	}
}

// A reverted history whose last marker disagrees with the requested effort
// sends no markers and the requested effort at the top level.
func TestEffortUpdateStaleMarkerFallsBack(t *testing.T) {
	req := effortUpdateRequest("claude-opus-5", provider.EffortHigh, provider.EffortLow)
	req.Reasoning = provider.EffortMedium
	if _, markers := effortUpdates(req); len(markers) != 0 {
		t.Fatalf("markers = %v, want none", markers)
	}
}

// The marker needs the mid-conversation output_config beta header.
func TestEffortUpdateBetaHeader(t *testing.T) {
	var beta string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		beta = r.Header.Get("anthropic-beta")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	p := New(Config{BaseURL: srv.URL})
	for _, tc := range []struct {
		model string
		want  bool
	}{{"claude-opus-5", true}, {"claude-opus-4-1", false}} {
		beta = ""
		for range p.Stream(context.Background(), effortUpdateRequest(tc.model, provider.EffortHigh, provider.EffortLow)) {
		}
		if got := strings.Contains(beta, EffortUpdatesBeta); got != tc.want {
			t.Errorf("%s: beta %q has marker beta = %v, want %v", tc.model, beta, got, tc.want)
		}
	}
}
