package bedrock

import (
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Ported from OpenCode ai/src/protocols/utils/bedrock-cache.ts.

// legacyClaude lists Claude generations without explicit cache points.
var legacyClaude = []string{"anthropic.claude-instant", "anthropic.claude-v1", "anthropic.claude-v2", "anthropic.claude-3-"}

// claude5m lists legacy releases that cache, but only for five minutes.
var claude5m = []string{
	"anthropic.claude-3-5-sonnet-20241022-v2:0",
	"anthropic.claude-3-5-haiku-20241022-v1:0",
	"anthropic.claude-3-7-sonnet-20250219-v1:0",
	"anthropic.claude-sonnet-4-20250514-v1:0",
	"anthropic.claude-opus-4-20250514-v1:0",
	"anthropic.claude-opus-4-1-20250805-v1:0",
}

func containsAny(id string, list []string) bool {
	for _, s := range list {
		if strings.Contains(id, s) {
			return true
		}
	}
	return false
}

// CacheTTL reports how a Bedrock model handles cache points. supportsCache is
// false when the model takes no cache point. ok is true when the model accepts
// a one-hour lifetime, and ttl is then "1h". Substring matching also covers
// regional prefixes and ARNs that carry the model id.
func CacheTTL(modelID string) (ttl string, ok bool, supportsCache bool) {
	short := containsAny(modelID, claude5m)
	supportsCache = strings.Contains(modelID, "anthropic.claude-") && (short || !containsAny(modelID, legacyClaude))
	if !short {
		return "1h", true, supportsCache
	}
	return "", false, supportsCache
}

// cachePointFor builds the cache point for a model, or reports false when the
// model takes none. A "1h" request on a model without one-hour support falls
// back to the default lifetime.
func cachePointFor(model string, c provider.CachePlan) (types.CachePointBlock, bool) {
	_, ok1h, supports := CacheTTL(model)
	if !supports {
		return types.CachePointBlock{}, false
	}
	ttl := c.TTL
	if ttl == "1h" && !ok1h {
		ttl = ""
	}
	return types.CachePointBlock{Type: types.CachePointTypeDefault, Ttl: types.CacheTTL(ttl)}, true
}
