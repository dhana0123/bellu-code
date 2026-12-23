// Package reasoning is the Reasoning_Mapper: pure functions that turn a
// provider.Effort into each provider family's native request options.
// Every mapper returns nil when no options apply.
package reasoning

import (
	"regexp"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Unclamped budgets per effort (Req 3.3, 3.7, 3.9).
var (
	AnthropicBudget = map[provider.Effort]int{provider.EffortLow: 2048, provider.EffortMedium: 8192, provider.EffortHigh: 24576}
	GoogleBudget    = map[provider.Effort]int{provider.EffortLow: 1024, provider.EffortMedium: 8192, provider.EffortHigh: 24576}
)

const (
	MinAnthropicBudget = 1024 // same as anthropic.minThinkingBudget and bedrock.minThinkingBudget
	MinGoogleBudget    = 512  // same as google.minThinkingBudget
)

// Active reports e is low, medium or high.
func Active(e provider.Effort) bool {
	switch e {
	case provider.EffortLow, provider.EffortMedium, provider.EffortHigh:
		return true
	}
	return false
}

// Anthropic returns {"thinking": {"type": "enabled", "budget_tokens": B}} with
// B = max(1024, min(AnthropicBudget[e], maxTokens-1)). It returns nil when
// !Active(e) or maxTokens <= 1024 (Req 3.3, 3.4).
func Anthropic(e provider.Effort, maxTokens int) map[string]any {
	if !Active(e) || maxTokens <= MinAnthropicBudget {
		return nil
	}
	b := min(AnthropicBudget[e], maxTokens-1)
	b = max(b, MinAnthropicBudget)
	return map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": b}}
}

// OpenAIResponses returns {"reasoning": {"effort": e, "summary": "auto"}} (Req 3.5).
func OpenAIResponses(e provider.Effort) map[string]any {
	if !Active(e) {
		return nil
	}
	return map[string]any{"reasoning": map[string]any{"effort": string(e), "summary": "auto"}}
}

// Compat returns {"reasoning_effort": e} (Req 3.6).
func Compat(e provider.Effort) map[string]any {
	if !Active(e) {
		return nil
	}
	return map[string]any{"reasoning_effort": string(e)}
}

// Google returns {"thinkingConfig": {"includeThoughts": true, "thinkingBudget": B}}
// with B = GoogleBudget[e], lowered below maxOut when maxOut > 0, then raised
// to at least 512 (the google.fitThinking rule) (Req 3.7).
func Google(e provider.Effort, maxOut int) map[string]any {
	if !Active(e) {
		return nil
	}
	b := GoogleBudget[e]
	if maxOut > 0 && b >= maxOut {
		b = maxOut - 1
	}
	b = max(b, MinGoogleBudget)
	return map[string]any{"thinkingConfig": map[string]any{"includeThoughts": true, "thinkingBudget": b}}
}

// Bedrock returns Anthropic(e, maxTokens) when IsBedrockAnthropic(model),
// else nil (Req 3.8, 3.11).
func Bedrock(model string, e provider.Effort, maxTokens int) map[string]any {
	if !IsBedrockAnthropic(model) {
		return nil
	}
	return Anthropic(e, maxTokens)
}

// claudeRe matches the same Claude ids as bedrock.claudeVersion.
var claudeRe = regexp.MustCompile(`(?:^|[./])claude-([a-z]+)-(\d+)(?:[.-](\d{1,2}))?(?:$|[-:@])`)

// IsBedrockAnthropic reports the model id contains "anthropic." or parses as
// a Claude id.
func IsBedrockAnthropic(model string) bool {
	id := strings.ToLower(model)
	return strings.Contains(id, "anthropic.") || claudeRe.MatchString(id)
}

// Merge writes every key of opts into body, replacing same-named keys, and
// returns whether any key was written (Req 3.10).
func Merge(body, opts map[string]any) bool {
	if body == nil {
		return false
	}
	for k, v := range opts {
		body[k] = v
	}
	return len(opts) > 0
}
