package google

import (
	"fmt"
	"testing"

	"pgregory.net/rapid"
)

// Feature: opencode-parity-gaps, Property 10: Gemini usage split
//
// Bellu contract (differs from the property wording "input = prompt - cached"):
// InputTokens stays the prompt total and CacheReadTokens is the cached count
// clamped to [0, InputTokens]; session cost subtracts the cache reads itself.
//
// **Validates: Requirements 9.1, 9.2, 9.3**
func TestPropertyGeminiUsageSplit(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		prompt := rapid.IntRange(0, 1_000_000).Draw(rt, "prompt")
		cached := rapid.IntRange(-100, 1_200_000).Draw(rt, "cached")
		f := streamUsage(t, fmt.Sprintf(`{"promptTokenCount":%d,"cachedContentTokenCount":%d,"candidatesTokenCount":5}`, prompt, cached))
		want := min(max(cached, 0), prompt)
		if f.CacheReadTokens != want || f.InputTokens != prompt {
			rt.Fatalf("prompt=%d cached=%d: input=%d cacheRead=%d, want input=%d cacheRead=%d", prompt, cached, f.InputTokens, f.CacheReadTokens, prompt, want)
		}
	})
}
