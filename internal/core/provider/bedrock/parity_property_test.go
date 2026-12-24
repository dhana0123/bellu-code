package bedrock

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Oracle written from OpenCode bedrock-cache.ts.
func ttlOracle(id string) (ttl1h, supported bool) {
	has := func(list ...string) bool {
		for _, s := range list {
			if strings.Contains(id, s) {
				return true
			}
		}
		return false
	}
	short := has("anthropic.claude-3-5-sonnet-20241022-v2:0", "anthropic.claude-3-5-haiku-20241022-v1:0",
		"anthropic.claude-3-7-sonnet-20250219-v1:0", "anthropic.claude-sonnet-4-20250514-v1:0",
		"anthropic.claude-opus-4-20250514-v1:0", "anthropic.claude-opus-4-1-20250805-v1:0")
	legacy := has("anthropic.claude-instant", "anthropic.claude-v1", "anthropic.claude-v2", "anthropic.claude-3-")
	return !short, strings.Contains(id, "anthropic.claude-") && (short || !legacy)
}

// Feature: opencode-parity-gaps, Property 11: Bedrock TTL eligibility
//
// **Validates: Requirements 10.1, 10.2, 10.3**
func TestPropertyBedrockTTLEligibility(t *testing.T) {
	base := []string{
		"anthropic.claude-3-5-sonnet-20241022-v2:0", "anthropic.claude-3-5-haiku-20241022-v1:0", "anthropic.claude-3-7-sonnet-20250219-v1:0",
		"anthropic.claude-sonnet-4-20250514-v1:0", "anthropic.claude-opus-4-20250514-v1:0", "anthropic.claude-opus-4-1-20250805-v1:0",
		"anthropic.claude-sonnet-4-5-20250929-v1:0", "anthropic.claude-haiku-4-5-20251001-v1:0", "anthropic.claude-3-haiku-20240307-v1:0",
		"anthropic.claude-instant-v1", "anthropic.claude-v2:1", "amazon.nova-pro-v1:0", "meta.llama3-70b", "",
	}
	rapid.Check(t, func(t *rapid.T) {
		id := rapid.SampledFrom(base).Draw(t, "base")
		id = rapid.SampledFrom([]string{"", "us.", "eu.", "global.", "arn:aws:bedrock:us-east-1:123:inference-profile/us."}).Draw(t, "prefix") + id
		if rapid.Bool().Draw(t, "random") {
			id = rapid.StringMatching(`[a-z0-9.:-]{0,24}`).Draw(t, "rid")
		}
		want1h, wantSup := ttlOracle(id)
		ttl, ok, sup := CacheTTL(id)
		if ok != want1h || sup != wantSup || (ok && ttl != "1h") || (!ok && ttl != "") {
			t.Fatalf("%q: got (%q,%v,%v) want 1h=%v sup=%v", id, ttl, ok, sup, want1h, wantSup)
		}
		req := rapid.SampledFrom([]string{"", "5m", "1h"}).Draw(t, "ttl")
		cp, has := cachePointFor(id, provider.CachePlan{TTL: req})
		if has != wantSup {
			t.Fatalf("%q: cache point present=%v want %v", id, has, wantSup)
		}
		if !has {
			return
		}
		wantTTL := req
		if req == "1h" && !want1h {
			wantTTL = ""
		}
		if string(cp.Ttl) != wantTTL {
			t.Fatalf("%q req %q: ttl %q want %q", id, req, cp.Ttl, wantTTL)
		}
	})
}
