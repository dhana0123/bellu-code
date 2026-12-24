package variant

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

var encryptedReasoning = []string{"reasoning.encrypted_content"}

// spread is `{...a, ...b}` over overlays: a later overlay's settings or body
// replaces the earlier one whole, as the object spread does.
func spread(os ...overlay) overlay {
	var out overlay
	for _, o := range os {
		if o.settings != nil {
			out.settings = o.settings
		}
		if o.body != nil {
			out.body = o.body
		}
	}
	return out
}

func reasoningEffort(effort string) overlay {
	return overlay{settings: map[string]any{"reasoningEffort": effort}}
}

func reasoningEnabled(enabled bool) overlay {
	return overlay{settings: map[string]any{"reasoning": map[string]any{"enabled": enabled}}}
}

func enableThinking(enabled bool) overlay {
	return overlay{settings: map[string]any{"enableThinking": enabled}}
}

func chatTemplate(kwargs map[string]any) overlay {
	return overlay{body: map[string]any{"chat_template_kwargs": kwargs}}
}

func templateToggle(key string) []Variant {
	return toggle(chatTemplate(map[string]any{key: false}), chatTemplate(map[string]any{key: true}))
}

func lower(m provider.ModelInfo) string { return strings.ToLower(m.ID) }

func has(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func openaiChat(_ provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	if s.Type != provider.SupportEffort {
		return nil
	}
	return efforts(valuesOr(s, defaultEfforts()), reasoningEffort)
}

// vertexChat: Vertex MaaS models switch thinking through the chat template.
// DeepSeek names the flag `thinking`; the others (GLM, Gemma) use
// `enable_thinking`.
func vertexChat(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	if s.Type != provider.SupportToggle {
		return openaiChat(m, s, all)
	}
	if strings.Contains(lower(m), "deepseek") {
		return templateToggle("thinking")
	}
	return templateToggle("enable_thinking")
}

func responsesEffort(effort string) overlay {
	return overlay{settings: map[string]any{
		"reasoningEffort":  effort,
		"reasoningSummary": "auto",
		"include":          encryptedReasoning,
	}}
}

func persistent() Variant { return newVariant("persistent", responsesEffort("disabled")) }

func responseVariants(values []string) []Variant {
	out := make([]Variant, 0, len(values))
	for _, v := range values {
		if v == "disabled" {
			out = append(out, persistent())
		} else {
			out = append(out, newVariant(v, responsesEffort(v)))
		}
	}
	return out
}

func openaiResponses(_ provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	if s.Type != provider.SupportEffort {
		return nil
	}
	return responseVariants(valuesOr(s, append(append([]string{"none", "minimal"}, defaultEfforts()...), "xhigh")))
}

func openResponses(_ provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	if s.Type != provider.SupportEffort {
		return nil
	}
	return responseVariants(valuesOr(s, defaultEfforts()))
}

// allToggle is `supports?.every(type === "toggle")`: false for no list.
func allToggle(all []provider.Support) bool {
	if all == nil {
		return false
	}
	for _, s := range all {
		if s.Type != provider.SupportToggle {
			return false
		}
	}
	return true
}

func googleInteractions(_ provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	// Budget models such as Gemini 2.5 do not accept "minimal" as an off switch.
	if s.Type == provider.SupportToggle && allToggle(all) {
		return toggle(
			overlay{settings: map[string]any{"thinkingLevel": "minimal"}},
			overlay{settings: map[string]any{"thinkingLevel": "high", "thinkingSummaries": "auto"}},
		)
	}
	if s.Type != provider.SupportEffort {
		return nil
	}
	return efforts(valuesOr(s, defaultEfforts()), func(e string) overlay {
		return overlay{settings: map[string]any{"thinkingLevel": e, "thinkingSummaries": "auto"}}
	})
}

func googleInteractionsImages(_ provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	gen := func(level string) overlay {
		return overlay{settings: map[string]any{"generation_config": map[string]any{"thinking_level": level}}}
	}
	if s.Type == provider.SupportToggle && allToggle(all) {
		return toggle(gen("minimal"), gen("high"))
	}
	if s.Type != provider.SupportEffort {
		return nil
	}
	return efforts(valuesOr(s, defaultEfforts()), gen)
}

func cloudflareAIGateway(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	switch {
	case strings.HasPrefix(m.ID, "openai/"):
		return openaiResponses(m, s, all)
	case strings.HasPrefix(m.ID, "anthropic/"):
		return anthropicMessages(m, s, all)
	}
	return openaiChat(m, s, all)
}

func deepseekChat(_ provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	switch s.Type {
	case provider.SupportEffort:
		return efforts(valuesOr(s, []string{"low", "high", "max"}), func(e string) overlay {
			if e == "none" {
				return thinkingBody("disabled")
			}
			return spread(reasoningEffort(e), thinkingBody("enabled"))
		})
	case provider.SupportToggle:
		return toggle(thinkingBody("disabled"), thinkingBody("enabled"))
	}
	return nil
}

func nvidiaChat(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	id := lower(m)
	switch {
	case strings.Contains(id, "deepseek-v4"):
		if s.Type == provider.SupportToggle {
			return templateToggle("thinking")
		}
		if s.Type != provider.SupportEffort {
			return nil
		}
		return efforts(valuesOr(s, []string{"none", "high", "max"}), func(e string) overlay {
			if e == "none" {
				return chatTemplate(map[string]any{"thinking": false})
			}
			return chatTemplate(map[string]any{"thinking": true, "reasoning_effort": e})
		})
	case has(id, "kimi-k2.6", "kimi-k2-6"):
		return templateToggle("thinking")
	case strings.Contains(id, "kimi-k3"):
		if s.Type == provider.SupportToggle {
			return templateToggle("thinking")
		}
		if s.Type != provider.SupportEffort {
			return nil
		}
		return efforts(valuesOr(s, []string{"low", "high", "max"}), reasoningEffort)
	case strings.Contains(id, "minimax-m3"):
		return toggle(
			chatTemplate(map[string]any{"thinking_mode": "disabled"}),
			chatTemplate(map[string]any{"thinking_mode": "enabled"}),
		)
	case strings.Contains(id, "glm"):
		return toggle(
			chatTemplate(map[string]any{"enable_thinking": false}),
			chatTemplate(map[string]any{"enable_thinking": true, "clear_thinking": false}),
		)
	}
	toggleOnly := has(id, "qwen", "gemma", "nemotron")
	switch s.Type {
	case provider.SupportEffort:
		if toggleOnly && !s.HasValues {
			return templateToggle("enable_thinking")
		}
		return openaiChat(m, s, all)
	case provider.SupportToggle:
		return templateToggle("enable_thinking")
	case provider.SupportBudget:
		return budgets(m, s, func(tokens int) overlay {
			return overlay{body: map[string]any{
				"chat_template_kwargs": map[string]any{"enable_thinking": true},
				"reasoning_budget":     tokens,
			}}
		}, 0)
	}
	return nil
}

// workersAITemplate: Workers AI ignores or rejects `reasoning_effort: "none"`
// on most models. Kimi's chat template reads `thinking`; the others read
// `enable_thinking`, so both are sent.
func workersAITemplate(enabled bool) overlay {
	return chatTemplate(map[string]any{"enable_thinking": enabled, "thinking": enabled})
}

func workersAIChat(_ provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	switch s.Type {
	case provider.SupportEffort:
		return efforts(valuesOr(s, defaultEfforts()), func(e string) overlay {
			if e == "none" {
				return workersAITemplate(false)
			}
			return reasoningEffort(e)
		})
	case provider.SupportToggle:
		return toggle(workersAITemplate(false), workersAITemplate(true))
	}
	return nil
}

func basetenTemplate(enable bool) overlay {
	return overlay{body: map[string]any{"chat_template_args": map[string]any{"enable_thinking": enable}}}
}

func basetenChat(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	id := lower(m)
	switch s.Type {
	case provider.SupportEffort:
		glm := has(id, "glm-5.2", "glm-5-2", "glm-5p2")
		return efforts(valuesOr(s, defaultEfforts()), func(e string) overlay {
			o := reasoningEffort(e)
			if glm {
				o = spread(o, basetenTemplate(e != "none"))
			}
			if strings.Contains(id, "deepseek-v4-pro-0813") && e != "none" {
				o = spread(o, thinkingBody("enabled"))
			}
			return o
		})
	case provider.SupportToggle:
		return toggle(basetenTemplate(false), basetenTemplate(true))
	}
	return nil
}

var deepinfraKimiCode = regexp.MustCompile(`(?i)kimi[-.]?k2[.-]7-code`)

func deepinfraChat(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	if deepinfraKimiCode.MatchString(m.ID) {
		return nil
	}
	reasoning := func(enabled bool) overlay {
		return overlay{body: map[string]any{"reasoning": map[string]any{"enabled": enabled}}}
	}
	switch s.Type {
	case provider.SupportEffort:
		return efforts(valuesOr(s, defaultEfforts()), reasoningEffort)
	case provider.SupportToggle:
		return toggle(reasoning(false), reasoning(true))
	}
	return nil
}

func openaiCompatible(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	if m.ProviderID == "nvidia" {
		return nvidiaChat(m, s, all)
	}
	return openaiChat(m, s, all)
}

func veniceChat(_ provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	switch s.Type {
	case provider.SupportEffort:
		return efforts(valuesOr(s, defaultEfforts()), reasoningEffort)
	case provider.SupportToggle:
		return toggle(reasoningEnabled(false), reasoningEnabled(true))
	}
	return nil
}

func moonshotChat(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	id := lower(m)
	toggleable := has(id, "k2.5", "k2-5", "k2.6", "k2-6")
	fixed := has(id, "k2-thinking", "k2.7-code", "k2-7-code")
	if fixed {
		return nil
	}
	if toggleable && (s.Type == provider.SupportToggle || (s.Type == provider.SupportEffort && !s.HasValues)) {
		return toggle(thinking("disabled", nil), thinking("enabled", nil))
	}
	if toggleable || s.Type != provider.SupportEffort {
		return nil
	}
	return efforts(valuesOr(s, []string{"low", "high", "max"}), reasoningEffort)
}

func alibabaChat(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	id := lower(m)
	fixed := has(id, "-thinking", "qwq", "deepseek-r1", "minimax-m2")
	switch s.Type {
	case provider.SupportEffort:
		if fixed && !s.HasValues {
			return nil
		}
		def := []string{"low", "medium", "xhigh"}
		if has(id, "glm", "deepseek") {
			def = []string{"high", "max"}
		}
		return efforts(valuesOr(s, def), func(e string) overlay {
			if e == "none" {
				return enableThinking(false)
			}
			return overlay{settings: map[string]any{"enableThinking": true, "reasoningEffort": e}}
		})
	case provider.SupportToggle:
		return toggle(enableThinking(false), enableThinking(true))
	case provider.SupportBudget:
		return budgets(m, s, func(tokens int) overlay {
			return overlay{settings: map[string]any{"enableThinking": true, "thinkingBudget": tokens}}
		}, alibabaThinkingBudgetMax)
	}
	return nil
}

var zaiVersion = regexp.MustCompile(`glm-?(\d+)(?:(?:[.-]|p)(\d+))?`)

func zaiChat(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	id := lower(m)
	major, minor := -1, 0 // major -1: NaN
	if g := zaiVersion.FindStringSubmatch(id); g != nil {
		major, _ = strconv.Atoi(g[1])
		if g[2] != "" {
			minor, _ = strconv.Atoi(g[2])
		}
	}
	coding := strings.Contains(m.Package, "zai-coding-plan")
	latest := coding || major < 0 || major > 5 || (major == 5 && minor >= 3)
	effort := major == 5 && minor == 2
	if s.Type == provider.SupportToggle || (!latest && !effort && s.Type == provider.SupportEffort && !s.HasValues) {
		if latest {
			return nil
		}
		return toggle(thinking("disabled", nil), thinking("enabled", map[string]any{"clear_thinking": false}))
	}
	if s.Type != provider.SupportEffort {
		return nil
	}
	def := []string{"high", "max"}
	if latest {
		def = []string{"low", "high", "max"}
	}
	return efforts(valuesOr(s, def), func(v string) overlay {
		if v == "none" || v == "minimal" {
			return thinking("disabled", nil)
		}
		return overlay{settings: map[string]any{
			"thinking":        map[string]any{"type": "enabled", "clear_thinking": false},
			"reasoningEffort": v,
		}}
	})
}

var minimaxM2 = regexp.MustCompile(`(?i)minimax[-.]?m2(?:[.-]|$)`)

func minimaxMessages(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	if minimaxM2.MatchString(m.ID) {
		return nil
	}
	if !(s.Type == provider.SupportToggle || (s.Type == provider.SupportEffort && !s.HasValues)) {
		return nil
	}
	return toggle(thinking("disabled", nil), thinking("adaptive", nil))
}

var kimiK2 = regexp.MustCompile(`(?i)kimi[-.]?k2`)

func moonshotMessages(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	if s.Type != provider.SupportEffort || kimiK2.MatchString(m.ID) {
		return nil
	}
	return efforts(valuesOr(s, []string{"low", "high", "max"}), func(e string) overlay {
		return overlay{settings: map[string]any{"effort": e}}
	})
}

func alibabaMessages(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	id := lower(m)
	switch s.Type {
	case provider.SupportEffort:
		def := []string{"low", "medium", "xhigh"}
		if has(id, "glm", "deepseek") {
			def = []string{"high", "max"}
		}
		return efforts(valuesOr(s, def), func(e string) overlay {
			if e == "none" {
				return thinking("disabled", nil)
			}
			return overlay{settings: merge(thinking("enabled", nil).settings, map[string]any{"effort": e})}
		})
	case provider.SupportToggle:
		return toggle(thinking("disabled", nil), thinking("enabled", nil))
	case provider.SupportBudget:
		return budgets(m, s, thinkingBudget, alibabaThinkingBudgetMax)
	}
	return nil
}

func zaiMessages(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	forced := has(lower(m), "glm-5.3", "glm-5-3", "glm-5p3")
	switch s.Type {
	case provider.SupportEffort:
		def := []string{"high", "max"}
		if forced {
			def = []string{"low", "high", "max"}
		}
		return efforts(valuesOr(s, def), func(e string) overlay {
			typ := "enabled"
			if e == "none" || e == "minimal" {
				typ = "disabled"
			}
			return overlay{settings: merge(thinking(typ, nil).settings, map[string]any{"effort": e})}
		})
	case provider.SupportToggle:
		if forced {
			return nil
		}
		return toggle(thinking("disabled", nil), thinking("enabled", nil))
	}
	return nil
}

func gemini(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	cfg := func(include bool, key string, v any) overlay {
		return overlay{settings: map[string]any{"thinkingConfig": map[string]any{"includeThoughts": include, key: v}}}
	}
	switch s.Type {
	case provider.SupportEffort:
		return efforts(valuesOr(s, defaultEfforts()), func(e string) overlay { return cfg(true, "thinkingLevel", e) })
	case provider.SupportToggle:
		return toggle(cfg(false, "thinkingBudget", 0), cfg(true, "thinkingBudget", -1))
	case provider.SupportBudget:
		return budgets(m, s, func(tokens int) overlay { return cfg(true, "thinkingBudget", tokens) }, 0)
	}
	return nil
}

func openrouter(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	switch s.Type {
	case provider.SupportEffort:
		return efforts(valuesOr(s, defaultEfforts()), func(e string) overlay {
			return overlay{settings: map[string]any{"reasoning": map[string]any{"effort": e}}}
		})
	case provider.SupportToggle:
		return toggle(reasoningEnabled(false), reasoningEnabled(true))
	case provider.SupportBudget:
		return budgets(m, s, func(tokens int) overlay {
			return overlay{settings: map[string]any{"reasoning": map[string]any{"max_tokens": tokens}}}
		}, 0)
	}
	return nil
}

func cohere(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	switch s.Type {
	case provider.SupportToggle:
		return toggle(thinking("disabled", nil), thinking("enabled", nil))
	case provider.SupportBudget:
		return budgets(m, s, func(tokens int) overlay {
			return thinking("enabled", map[string]any{"tokenBudget": tokens})
		}, 0)
	}
	return nil
}

func vercelGateway(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	switch {
	case strings.HasPrefix(m.ID, "openai/gpt-"):
		return openaiResponses(m, s, all)
	case strings.HasPrefix(m.ID, "spacexai/grok-"):
		return openResponses(m, s, all)
	}
	return vercelMessages(m, s, all)
}

func vercelResponses(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	if strings.HasPrefix(m.ID, "openai/gpt-") {
		return openaiResponses(m, s, all)
	}
	return openResponses(m, s, all)
}

func vercelMessages(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	if strings.HasPrefix(m.ID, "anthropic/") {
		return anthropicMessages(m, s, all)
	}
	return vercelChat(m, s, all)
}

func vercelChat(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	switch s.Type {
	case provider.SupportEffort:
		return openaiChat(m, s, all)
	case provider.SupportToggle:
		return toggle(thinking("disabled", nil), thinking("adaptive", nil))
	case provider.SupportBudget:
		ceiling := m.OutputLimit
		if strings.HasPrefix(m.ID, "alibaba/") {
			ceiling = alibabaThinkingBudgetMax
		}
		return budgets(m, s, thinkingBudget, ceiling)
	}
	return nil
}

func sapAICore(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	id := m.ID
	sap := func(params map[string]any) overlay {
		return overlay{settings: map[string]any{"modelParams": params}}
	}
	fields := func(f map[string]any) overlay {
		return sap(map[string]any{"additionalModelRequestFields": f})
	}
	typ := func(t string) map[string]any { return map[string]any{"thinking": map[string]any{"type": t}} }
	cfg := func(include bool, key string, v any) overlay {
		return sap(map[string]any{"thinkingConfig": map[string]any{"includeThoughts": include, key: v}})
	}
	switch s.Type {
	case provider.SupportEffort:
		return efforts(valuesOr(s, defaultEfforts()), func(e string) overlay {
			switch {
			case strings.Contains(id, "anthropic"):
				f := map[string]any{"output_config": map[string]any{"effort": e}}
				if !claudeInfo(m).manual {
					f["thinking"] = adaptiveThinking()
				}
				return fields(f)
			case strings.Contains(id, "gemini"):
				return cfg(true, "thinkingLevel", e)
			case strings.Contains(id, "amazon--nova"):
				return fields(map[string]any{"output_config": map[string]any{"effort": e}})
			}
			return sap(map[string]any{"reasoning_effort": e})
		})
	case provider.SupportToggle:
		switch {
		case strings.Contains(id, "gemini"):
			return toggle(cfg(false, "thinkingBudget", 0), cfg(true, "thinkingBudget", -1))
		case strings.Contains(id, "cohere"):
			return toggle(sap(typ("disabled")), sap(typ("enabled")))
		case strings.Contains(id, "amazon--nova"):
			return toggle(fields(typ("disabled")), fields(typ("enabled")))
		case strings.Contains(id, "anthropic"):
			return toggle(fields(typ("disabled")), fields(map[string]any{"thinking": adaptiveThinking()}))
		}
		return nil
	case provider.SupportBudget:
		switch {
		case strings.Contains(id, "anthropic"):
			return budgets(m, s, func(tokens int) overlay {
				return fields(map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": tokens}})
			}, anthropicOutputTokenMax)
		case strings.Contains(id, "gemini"):
			return budgets(m, s, func(tokens int) overlay { return cfg(true, "thinkingBudget", tokens) }, 0)
		case strings.Contains(id, "cohere"):
			return budgets(m, s, func(tokens int) overlay {
				return sap(map[string]any{"thinking": map[string]any{"type": "enabled", "token_budget": tokens}})
			}, 0)
		}
	}
	return nil
}

// gitlabAnthropic: gitlab-ai-provider reads `providerOptions.gitlab.thinking`
// (Anthropic) and `providerOptions.gitlab.reasoningEffort` (OpenAI). Its
// adaptive thinking config carries the effort inline.
func gitlabAnthropic(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	info := claudeInfo(m)
	adaptive := func(effort string) overlay {
		return thinking("adaptive", map[string]any{"effort": effort})
	}
	switch s.Type {
	case provider.SupportEffort:
		if info.manual {
			return gitlabAnthropic(m, provider.Support{Type: provider.SupportBudget, Min: ptr(1024)}, nil)
		}
		def := append(defaultEfforts(), "xhigh", "max")
		if info.major == 4 && info.minor == 6 {
			def = append(defaultEfforts(), "max")
		}
		return efforts(valuesOr(s, def), func(e string) overlay {
			if e == "none" {
				return thinking("disabled", nil)
			}
			return adaptive(e)
		})
	case provider.SupportToggle:
		if info.always {
			return nil
		}
		enabled := adaptive("high")
		if info.manual {
			var ok bool
			if enabled, ok = manualThinking(m); !ok {
				return nil
			}
		}
		return toggle(thinking("disabled", nil), enabled)
	case provider.SupportBudget:
		return budgets(m, s, thinkingBudget, anthropicOutputTokenMax)
	}
	return nil
}

func gitlab(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant {
	id := lower(m)
	switch {
	case strings.HasPrefix(id, "duo-workflow"):
		return nil
	case claudeInfo(m).family != "":
		return gitlabAnthropic(m, s, all)
	case has(id, "gpt", "codex"):
		return openaiChat(m, s, all)
	}
	return nil
}

// apiProtocols is API_PROTOCOLS: the default protocol by API name.
var apiProtocols = map[string]protocol{
	"chat-completions":    openaiChat,
	"responses":           openaiResponses,
	"messages":            anthropicMessages,
	"generate-content":    gemini,
	"google-images":       gemini,
	"interactions":        googleInteractions,
	"interactions-images": googleInteractionsImages,
	"mistral-chat":        openaiChat,
	"converse":            bedrockConverse,
	"cohere-chat":         cohere,
}

// providerAPIProtocols is PROVIDER_API_PROTOCOLS: provider-specific dialects
// keyed "provider:api".
var providerAPIProtocols = map[string]protocol{
	"alibaba:chat-completions":               alibabaChat,
	"alibaba:messages":                       alibabaMessages,
	"baseten:chat-completions":               basetenChat,
	"cloudflare-ai-gateway:chat-completions": cloudflareAIGateway,
	"cloudflare-workers-ai:chat-completions": workersAIChat,
	"deepinfra:chat-completions":             deepinfraChat,
	"deepseek:chat-completions":              deepseekChat,
	"digitalocean:responses":                 openResponses,
	"google-vertex:chat-completions":         vertexChat,
	"google-vertex:responses":                openResponses,
	"minimax:messages":                       minimaxMessages,
	"moonshotai:chat-completions":            moonshotChat,
	"moonshotai:messages":                    moonshotMessages,
	"openai-compatible:chat-completions":     openaiCompatible,
	"openai-compatible:responses":            openResponses,
	"openrouter:chat-completions":            openrouter,
	"openrouter:responses":                   openResponses,
	"venice:chat-completions":                veniceChat,
	"venice:responses":                       openResponses,
	"vercel-ai-gateway:chat-completions":     vercelChat,
	"vercel-ai-gateway:messages":             vercelMessages,
	"vercel-ai-gateway:responses":            vercelResponses,
	"xai:responses":                          openResponses,
	"zai:chat-completions":                   zaiChat,
	"zai-coding-plan:chat-completions":       zaiChat,
	"zai-coding-plan:messages":               zaiMessages,
}

// packageOverrides is PACKAGE_OVERRIDES: multi-API root entrypoints whose
// model-id dispatch differs from their probed default API. A nil entry means
// no protocol.
var packageOverrides = map[string]protocol{
	"@opencode/ai/providers/vercel-ai-gateway": vercelGateway,
	"@opencode/ai/providers/opencode":          nil,
}

// packageAliases are the legacy specifiers of provider-packages.ts.
var packageAliases = map[string]string{
	"@opencode/ai/providers/openai-compatible-responses": "@opencode/ai/providers/openai-compatible/responses",
}

// aisdkProtocols is AISDK_PROTOCOLS: AI SDK packages that are not bundled
// entrypoints, keyed with the "aisdk:" prefix.
var aisdkProtocols = map[string]protocol{
	"aisdk:venice-ai-sdk-provider":            veniceChat,
	"aisdk:@ai-sdk/gateway":                   vercelGateway,
	"aisdk:@jerome-benoit/sap-ai-provider-v2": sapAICore,
	"aisdk:@jerome-benoit/sap-ai-provider":    sapAICore,
	"aisdk:gitlab-ai-provider":                gitlab,
}
