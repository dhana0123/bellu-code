package openai

import (
	"encoding/json"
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
// model without configuration updates.
//
// **Validates: Requirements 8.1-8.5**
func TestEffortUpdateGolden(t *testing.T) {
	cases := map[string]provider.Request{
		"effort_update_changed":     effortUpdateRequest("gpt-6", provider.EffortMedium, provider.EffortMedium, provider.EffortLow, provider.EffortHigh),
		"effort_update_unchanged":   effortUpdateRequest("gpt-6", provider.EffortMedium, provider.EffortMedium),
		"effort_update_unsupported": effortUpdateRequest("gpt-5", provider.EffortMedium, provider.EffortLow),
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
