package openai

import (
	"context"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

// Feature: adaptive-model-layer, Property 15: Reasoning-off retry stays possible
//
// **Validates: Requirements 11.1, 12.1, 12.2**
func TestPropertyReasoningSentMatchesKeysWritten(t *testing.T) {
	srv := streamprop.RejectServer(t)
	rapid.Check(t, func(t *rapid.T) {
		p := New(Config{BaseURL: srv.URL})
		req := streamprop.GenRequest(t, []string{"gpt-5", "o3", "gpt-4o"})
		req.Reasoning = streamprop.GenAnyEffort(t, "effort")
		_, wrote := p.body(req)
		streamprop.CheckReasoningSent(t, p.Stream(context.Background(), req), wrote)
	})
}
