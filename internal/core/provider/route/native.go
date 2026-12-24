// Package route ports the package routing of aisdk-native.ts and models-dev.ts:
// it maps a catalog model to an SDK package, a wire API and a base URL.
package route

// Prefix is the specifier prefix of every native package.
const Prefix = "@opencode/ai/providers/"

// AISDKPrefix marks an AI SDK package that has no native package.
const AISDKPrefix = "aisdk:"

// PACKAGES maps a catalog npm package to its native package specifier.
var PACKAGES = map[string]string{
	"@ai-sdk/amazon-bedrock":          Prefix + "amazon-bedrock",
	"@ai-sdk/alibaba":                 Prefix + "alibaba/chat",
	"@ai-sdk/anthropic":               Prefix + "anthropic",
	"@ai-sdk/azure":                   Prefix + "azure/responses",
	"@ai-sdk/cerebras":                Prefix + "cerebras",
	"@ai-sdk/cohere":                  Prefix + "cohere",
	"@ai-sdk/deepinfra":               Prefix + "deepinfra",
	"@ai-sdk/google":                  Prefix + "google",
	"@ai-sdk/google-vertex":           Prefix + "google-vertex",
	"@ai-sdk/google-vertex/anthropic": Prefix + "google-vertex/messages",
	"@ai-sdk/groq":                    Prefix + "groq",
	"@ai-sdk/mistral":                 Prefix + "mistral",
	"@ai-sdk/openai":                  Prefix + "openai",
	"@ai-sdk/openai-compatible":       Prefix + "openai-compatible",
	"@ai-sdk/togetherai":              Prefix + "togetherai",
	"@ai-sdk/xai":                     Prefix + "xai",
	"@ai-sdk/gateway":                 Prefix + "vercel-ai-gateway",
	"@openrouter/ai-sdk-provider":     Prefix + "openrouter",
	"ai-gateway-provider":             Prefix + "cloudflare-ai-gateway",
	"venice-ai-sdk-provider":          Prefix + "venice",
}

const (
	npmCompat    = "@ai-sdk/openai-compatible"
	npmAnthropic = "@ai-sdk/anthropic"
	npmOpenAI    = "@ai-sdk/openai"
)

// protocols is protocols(name) of aisdk-native.ts.
func protocols(name string) map[string]string {
	return map[string]string{
		npmCompat:    Prefix + name + "/chat",
		npmAnthropic: Prefix + name + "/messages",
		npmOpenAI:    Prefix + name + "/responses",
	}
}

func only(npm, pkg string) map[string]string { return map[string]string{npm: pkg} }

// HOSTS maps a catalog provider id and npm package to the package that host
// uses in place of the PACKAGES entry.
var HOSTS = buildHosts()

func buildHosts() map[string]map[string]string {
	h := map[string]map[string]string{
		"baseten": only(npmCompat, Prefix+"baseten"),
		"cloudflare-ai-gateway": {
			npmAnthropic:          Prefix + "cloudflare-ai-gateway",
			npmOpenAI:             Prefix + "cloudflare-ai-gateway",
			npmCompat:             Prefix + "cloudflare-ai-gateway",
			"ai-gateway-provider": Prefix + "cloudflare-ai-gateway",
		},
		"cohere":                only(npmCompat, Prefix+"cohere/chat"),
		"cloudflare-workers-ai": only(npmCompat, Prefix+"cloudflare-workers-ai"),
		"deepseek":              only(npmCompat, Prefix+"deepseek"),
		"digitalocean":          only(npmCompat, Prefix+"digitalocean"),
		"fireworks-ai":          only(npmCompat, Prefix+"fireworks"),
		"google-vertex": {
			npmCompat:         Prefix + "google-vertex/chat",
			"@ai-sdk/mistral": Prefix + "google-vertex/mistral",
		},
		"zai":     only(npmCompat, Prefix+"zai/chat"),
		"zhipuai": only(npmCompat, Prefix+"zai/chat"),
	}
	groups := map[string][]string{
		"alibaba":         {"alibaba", "alibaba-cn", "alibaba-coding-plan", "alibaba-coding-plan-cn", "alibaba-token-plan", "alibaba-token-plan-cn"},
		"moonshot":        {"kimi-for-coding", "moonshotai", "moonshotai-cn"},
		"meta":            {"meta"},
		"minimax":         {"minimax", "minimax-cn", "minimax-coding-plan", "minimax-cn-coding-plan"},
		"zai-coding-plan": {"zai-coding-plan", "zhipuai-coding-plan"},
	}
	for name, ids := range groups {
		for _, id := range ids {
			h[id] = protocols(name)
		}
	}
	return h
}

// Context is the model identity Native needs.
type Context struct {
	ProviderID string
	ModelID    string
	Shape      string // "responses" | "completions" | ""
}

// Native ports native(): HOSTS first, then the azure chat switch, then
// PACKAGES. It reports false for an npm package with no native package.
func Native(npm string, c Context) (string, bool) {
	if pkg, ok := HOSTS[c.ProviderID][npm]; ok && pkg != "" {
		return pkg, true
	}
	if npm == "@ai-sdk/azure" && c.Shape == "completions" {
		return Prefix + "azure/chat", true
	}
	pkg, ok := PACKAGES[npm]
	return pkg, ok
}
