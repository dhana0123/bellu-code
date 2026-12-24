package route_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/route"
)

// oracle is written from OpenCode: models-dev/v1.ts RESPONSES_BY_DEFAULT
// (azure, xai call Responses unless the catalog shape is completions),
// aisdk-native.ts azureChat, and github-copilot/models.ts fallbackEndpoint.
func oracle(providerID, modelID string, pkg string, hasInfo bool) (route.API, string) {
	catalogChat := false
	if hasInfo {
		switch pkg {
		case route.Prefix + "openai-compatible", route.Prefix + "azure/chat", route.Prefix + "azure/messages":
			catalogChat = providerID == "azure" || (providerID == "xai" && pkg == route.Prefix+"openai-compatible")
		}
	}
	switch providerID {
	case "azure":
		if catalogChat {
			return route.APIChat, route.Prefix + "azure/chat"
		}
		return route.APIResponses, route.Prefix + "azure/responses"
	case "xai":
		if catalogChat {
			return route.APIChat, route.Prefix + "openai-compatible"
		}
		return route.APIResponses, route.Prefix + "xai"
	}
	// github-copilot
	responses := hasInfo && pkg == route.Prefix+"openai"
	if !responses {
		id := modelID
		n, digits := 0, 0
		if len(id) > 4 && id[:4] == "gpt-" {
			for _, c := range id[4:] {
				if c < '0' || c > '9' {
					break
				}
				n, digits = n*10+int(c-'0'), digits+1
			}
		}
		lower := id // OpenCode matches case-sensitively
		switch {
		case lower == "gpt-5-chat-latest":
		case digits > 0 && lower[:4] == "gpt-":
			responses = n >= 5 && !hasPrefix(lower, "gpt-5-mini")
		case hasPrefix(lower, "grok-") || hasPrefix(lower, "mai-code-"):
			responses = true
		}
	}
	if responses {
		return route.APIResponses, route.Prefix + "openai-compatible-responses"
	}
	return route.APIChat, route.Prefix + "openai-compatible"
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }

// Feature: opencode-parity-gaps, Property 8: Route matches OpenCode
//
// **Validates: Requirements 7.1, 7.2, 7.3, 7.4, 7.5**
func TestPropertyRouteMatchesOpenCode(t *testing.T) {
	models := []string{"gpt-5", "gpt-5.1-codex", "gpt-5-mini", "gpt-5-mini-2025", "gpt-5-chat-latest", "gpt-6", "gpt-10", "gpt-4o", "gpt-4.1",
		"grok-4", "grok-code-fast-1", "mai-code-1", "claude-sonnet-4", "o3", "o4-mini", "GPT-5", "Grok-3"}
	pkgs := []string{"", route.Prefix + "azure/responses", route.Prefix + "azure/chat", route.Prefix + "azure/messages",
		route.Prefix + "openai-compatible", route.Prefix + "xai", route.Prefix + "openai", route.Prefix + "anthropic"}
	rapid.Check(t, func(t *rapid.T) {
		prov := rapid.SampledFrom([]string{"azure", "xai", "github-copilot"}).Draw(t, "provider")
		model := rapid.OneOf(rapid.SampledFrom(models), rapid.StringMatching(`[a-z0-9.-]{0,16}`)).Draw(t, "model")
		pkg := rapid.SampledFrom(pkgs).Draw(t, "pkg")
		hasInfo := rapid.Bool().Draw(t, "hasInfo")
		var info *provider.ModelInfo
		if hasInfo {
			info = &provider.ModelInfo{ProviderID: prov, ID: model, Package: pkg}
		}
		api, p := route.Select(prov, model, info)
		wantAPI, wantPkg := oracle(prov, model, pkg, hasInfo)
		if api != wantAPI || p != wantPkg {
			t.Fatalf("%s/%s pkg=%q info=%v: got %s %s, want %s %s", prov, model, pkg, hasInfo, api, p, wantAPI, wantPkg)
		}
	})
}
