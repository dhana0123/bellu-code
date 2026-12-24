package route

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
)

func model(npm, api, shape string) catalog.Model {
	return catalog.Model{ID: "m", Route: catalog.RouteFields{NPM: npm, API: api, Shape: shape}}
}

func TestPackagesTable(t *testing.T) {
	rows := []struct {
		npm     string
		pkg     string
		api     API
		adapter Adapter
	}{
		{"@ai-sdk/anthropic", "anthropic", APIMessages, AdapterAnthropic},
		{"@ai-sdk/openai", "openai", APIResponses, AdapterOpenAI},
		{"@ai-sdk/google", "google", APIGenerate, AdapterGoogle},
		{"@ai-sdk/amazon-bedrock", "amazon-bedrock", APIConverse, AdapterBedrock},
		{"@ai-sdk/openai-compatible", "openai-compatible", APIChat, AdapterOpenAICompat},
		{"@ai-sdk/alibaba", "alibaba/chat", APIChat, AdapterOpenAICompat},
		{"@ai-sdk/cerebras", "cerebras", APIChat, AdapterOpenAICompat},
		{"@ai-sdk/deepinfra", "deepinfra", APIChat, AdapterOpenAICompat},
		{"@ai-sdk/groq", "groq", APIChat, AdapterOpenAICompat},
		{"@ai-sdk/togetherai", "togetherai", APIChat, AdapterOpenAICompat},
		{"@ai-sdk/mistral", "mistral", APIMistralChat, AdapterOpenAICompat},
		{"@ai-sdk/xai", "xai", APIResponses, AdapterOpenAI},
		{"@ai-sdk/azure", "azure/responses", APIResponses, AdapterOpenAI},
		{"@openrouter/ai-sdk-provider", "openrouter", APIChat, AdapterOpenAICompat},
	}
	for _, r := range rows {
		t.Run(r.npm, func(t *testing.T) {
			got, ok := Resolve("p", model(r.npm, "https://x/v1", ""))
			if !ok || got.Package != Prefix+r.pkg || got.API != r.api {
				t.Fatalf("got %+v ok=%v", got, ok)
			}
			if a, _ := AdapterFor(got.API); a != r.adapter {
				t.Fatalf("adapter %s, want %s", a, r.adapter)
			}
		})
	}
}

func TestHosts(t *testing.T) {
	rows := []struct {
		id, npm, pkg string
		api          API
	}{
		{"deepseek", npmCompat, "deepseek", APIChat},
		{"fireworks-ai", npmCompat, "fireworks", APIChat},
		{"moonshotai", npmCompat, "moonshot/chat", APIChat},
		{"moonshotai", npmAnthropic, "moonshot/messages", APIMessages},
		{"moonshotai", npmOpenAI, "moonshot/responses", APIResponses},
		{"zai", npmCompat, "zai/chat", APIChat},
		{"alibaba", npmCompat, "alibaba/chat", APIChat},
		{"alibaba", npmAnthropic, "alibaba/messages", APIMessages},
		{"alibaba", npmOpenAI, "alibaba/responses", APIResponses},
		{"cohere", npmCompat, "cohere/chat", APIChat},
	}
	for _, r := range rows {
		t.Run(r.id+"/"+r.npm, func(t *testing.T) {
			got, ok := Resolve(r.id, model(r.npm, "https://x", ""))
			if !ok || got.Package != Prefix+r.pkg || got.API != r.api || got.BaseURL != "https://x" {
				t.Fatalf("got %+v ok=%v", got, ok)
			}
		})
	}
}

func TestResponsesDefaultAndShape(t *testing.T) {
	for _, npm := range []string{"@ai-sdk/openai", "@ai-sdk/azure", "@ai-sdk/xai"} {
		if r, _ := Resolve("p", model(npm, "", "")); r.API != APIResponses {
			t.Errorf("%s default api %s", npm, r.API)
		}
		if r, _ := Resolve("p", model(npm, "", "completions")); r.API != APIChat {
			t.Errorf("%s completions api %s", npm, r.API)
		}
	}
	if r, _ := Resolve("p", model(npmCompat, "u", "responses")); r.API != APIResponses {
		t.Errorf("responses shape api %s", r.API)
	}
	if r, _ := Resolve("p", model("@ai-sdk/azure", "", "completions")); r.Package != Prefix+"azure/chat" {
		t.Errorf("azure completions package %s", r.Package)
	}
}

func TestBaseURL(t *testing.T) {
	if r, _ := Resolve("p", model(npmCompat, "", "")); r.BaseURL != "" {
		t.Errorf("empty api gave %q", r.BaseURL)
	}
	if r, _ := Resolve("p", model(npmCompat, "https://a", "")); r.BaseURL != "https://a" {
		t.Errorf("base url %q", r.BaseURL)
	}
	for _, npm := range []string{"@ai-sdk/amazon-bedrock", "@ai-sdk/azure"} {
		if r, _ := Resolve("p", model(npm, "https://a", "")); r.BaseURL != "" {
			t.Errorf("%s builds its own URL, got %q", npm, r.BaseURL)
		}
	}
}

func TestCompat(t *testing.T) {
	m := model(npmCompat, "u", "")
	m.ReasoningField, m.MaxTokensField = "reasoning_content", "max_completion_tokens"
	r, ok := Resolve("p", m)
	if !ok || r.Compat != (Compat{ReasoningField: "reasoning_content", MaxTokensField: "max_completion_tokens"}) {
		t.Fatalf("got %+v", r)
	}
}

// Native packages declare compatibility defaults (groq.ts and friends); the
// catalog value of a model wins over them.
func TestPackageCompatDefaults(t *testing.T) {
	r, ok := Resolve("groq", model("@ai-sdk/groq", "https://api.groq.com/openai/v1", ""))
	if !ok || r.Compat != (Compat{ReasoningField: "reasoning", MaxTokensField: "max_completion_tokens"}) {
		t.Fatalf("groq: %+v", r)
	}
	m := model("@ai-sdk/groq", "u", "")
	m.ReasoningField = "reasoning_content"
	if r, _ := Resolve("groq", m); r.Compat != (Compat{ReasoningField: "reasoning_content", MaxTokensField: "max_completion_tokens"}) {
		t.Fatalf("catalog field lost: %+v", r.Compat)
	}
	if r, _ := Resolve("deepseek", model(npmCompat, "https://api.deepseek.com", "")); r.Compat != (Compat{MaxTokensField: "max_tokens"}) {
		t.Fatalf("deepseek: %+v", r.Compat)
	}
	if r, _ := Resolve("p", model(npmCompat, "u", "")); r.Compat != (Compat{}) {
		t.Fatalf("plain compat: %+v", r.Compat)
	}
}

func TestNotRoutable(t *testing.T) {
	cases := []struct{ id, npm string }{
		{"cohere", "@ai-sdk/cohere"},
		{"google-vertex", "@ai-sdk/google-vertex"},
		{"google-vertex", "@ai-sdk/google-vertex/anthropic"},
		{"google-vertex", npmCompat},
		{"google-vertex", "@ai-sdk/mistral"},
		{"vercel", "@ai-sdk/gateway"},
		{"cloudflare-ai-gateway", "ai-gateway-provider"},
		{"cloudflare-ai-gateway", npmCompat},
		{"cloudflare-workers-ai", npmCompat},
		{"venice", "venice-ai-sdk-provider"},
		{"sap-ai-core", "@jerome-benoit/sap-ai-provider"},
		{"sap-ai-core", "@jerome-benoit/sap-ai-provider-v2"},
		{"gitlab", "gitlab-ai-provider"},
		{"watsonx", "watsonx-ai-provider"},
		{"x", ""},
	}
	for _, c := range cases {
		t.Run(c.id+"/"+c.npm, func(t *testing.T) {
			if r, ok := Resolve(c.id, model(c.npm, "https://x", "")); ok {
				t.Fatalf("routable: %+v", r)
			}
		})
	}
	if r, _ := Resolve("gitlab", model("gitlab-ai-provider", "", "")); r.Package != "aisdk:gitlab-ai-provider" {
		t.Errorf("package %q", r.Package)
	}
}

func TestEveryPackageHasSpec(t *testing.T) {
	check := func(pkg string) {
		if _, ok := Packages[pkg]; !ok {
			t.Errorf("no spec for %s", pkg)
		}
	}
	for _, p := range PACKAGES {
		check(p)
	}
	for _, hs := range HOSTS {
		for _, p := range hs {
			check(p)
		}
	}
	check(Prefix + "azure/chat")
}

func TestAdapterForUnknown(t *testing.T) {
	if _, ok := AdapterFor(APICohereChat); ok {
		t.Error("cohere-chat has an adapter")
	}
}
