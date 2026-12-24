package openaicompat

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Feature: adaptive-model-layer, Property 17: Output limit is written to the declared field
//
// **Validates: Requirements 6.6, 6.7, 6.8**
func TestPropertyOutputLimitDeclaredField(t *testing.T) {
	fields := []string{"", "max_tokens", "max_completion_tokens"}
	rapid.Check(t, func(t *rapid.T) {
		field := rapid.SampledFrom(fields).Draw(t, "field")
		viaInfo := rapid.Bool().Draw(t, "viaInfo")
		limit := rapid.IntRange(1, 1_000_000).Draw(t, "limit")
		cfg := Config{BaseURL: "http://localhost"}
		req := provider.Request{Model: "m", MaxOut: limit,
			Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}}
		if viaInfo {
			req.Info = &provider.ModelInfo{ID: "m", MaxTokensField: field}
		} else {
			cfg.Compat.MaxTokensField = field
		}
		body := New(cfg).buildBody(req)
		want := field
		if want == "" {
			want = "max_tokens"
		}
		for _, k := range []string{"max_tokens", "max_completion_tokens"} {
			v, has := body[k]
			if k == want {
				if !has || v != limit {
					t.Fatalf("%s = %v, want %d", k, v, limit)
				}
			} else if has {
				t.Fatalf("unexpected %s = %v", k, v)
			}
		}
	})
}
