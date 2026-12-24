package variant

// Wire translators turn the camelCase AI SDK settings of a Variant into the
// request fields of one protocol. Variants are cached and shared, so every
// translator builds new maps and never writes into its input.

// AnthropicWire maps settings.thinking{type,display,budgetTokens} to
// thinking{type,display,budget_tokens} and settings.effort to
// output_config.effort. Body is merged as is.
func AnthropicWire(v Variant) map[string]any {
	out := map[string]any{}
	if t, ok := v.Settings["thinking"].(map[string]any); ok {
		out["thinking"] = snakeThinking(t)
	}
	if e, ok := v.Settings["effort"]; ok {
		out["output_config"] = map[string]any{"effort": e}
	}
	return mergeBody(out, v.Body)
}

// BedrockWire returns additionalModelRequestFields: a copy of
// Body["additionalModelRequestFields"] plus thinking (and output_config
// for a typed effort) taken from Settings. thinkingBudget is the typed
// thinking budget, 0 when none.
func BedrockWire(v Variant) (extra map[string]any, thinkingBudget int) {
	extra = map[string]any{}
	if t, ok := v.Settings["thinking"].(map[string]any); ok {
		th := snakeThinking(t)
		extra["thinking"] = th
		thinkingBudget = intOf(th["budget_tokens"])
	}
	if e, ok := v.Settings["effort"]; ok {
		extra["output_config"] = map[string]any{"effort": e}
	}
	if f, ok := v.Body["additionalModelRequestFields"].(map[string]any); ok {
		extra = mergeBody(extra, f)
	}
	if len(extra) == 0 {
		return nil, 0
	}
	return extra, thinkingBudget
}

// GoogleWire returns thinkingConfig (includeThoughts, thinkingLevel or
// thinkingBudget) as a copy of settings.thinkingConfig.
func GoogleWire(v Variant) map[string]any {
	out := map[string]any{}
	if c, ok := v.Settings["thinkingConfig"].(map[string]any); ok {
		out["thinkingConfig"] = cloneMap(c)
	}
	return mergeBody(out, v.Body)
}

// ResponsesWire maps reasoningEffort and reasoningSummary to
// reasoning{effort,summary} and passes include through.
func ResponsesWire(v Variant) map[string]any {
	out := map[string]any{}
	r := map[string]any{}
	if e, ok := v.Settings["reasoningEffort"]; ok {
		r["effort"] = e
	}
	if s, ok := v.Settings["reasoningSummary"]; ok {
		r["summary"] = s
	}
	if len(r) > 0 {
		out["reasoning"] = r
	}
	if inc, ok := v.Settings["include"]; ok {
		out["include"] = cloneValue(inc)
	}
	return mergeBody(out, v.Body)
}

// ChatWire maps reasoningEffort to reasoning_effort, thinking to thinking,
// enableThinking to enable_thinking, thinkingBudget to thinking_budget and
// reasoning (OpenRouter) as is. Body is merged as is.
func ChatWire(v Variant) map[string]any {
	out := map[string]any{}
	if e, ok := v.Settings["reasoningEffort"]; ok {
		out["reasoning_effort"] = e
	}
	if t, ok := v.Settings["thinking"].(map[string]any); ok {
		out["thinking"] = snakeThinking(t)
	}
	if e, ok := v.Settings["enableThinking"]; ok {
		out["enable_thinking"] = e
	}
	if b, ok := v.Settings["thinkingBudget"]; ok {
		out["thinking_budget"] = b
	}
	if r, ok := v.Settings["reasoning"]; ok {
		out["reasoning"] = cloneValue(r)
	}
	return mergeBody(out, v.Body)
}

// Merge writes every key of opts into body, replacing same-named keys, and
// reports whether any key was written.
func Merge(body, opts map[string]any) bool {
	if body == nil {
		return false
	}
	for k, v := range opts {
		body[k] = v
	}
	return len(opts) > 0
}

// snakeThinking copies a thinking setting, renaming the AI SDK keys
// budgetTokens and tokenBudget to budget_tokens and token_budget.
func snakeThinking(t map[string]any) map[string]any {
	out := make(map[string]any, len(t))
	for k, v := range t {
		switch k {
		case "budgetTokens":
			k = "budget_tokens"
		case "tokenBudget":
			k = "token_budget"
		}
		out[k] = cloneValue(v)
	}
	return out
}

// mergeBody adds a copy of body to out. Where both hold an object for a key
// the objects merge with body winning; otherwise body replaces. It returns
// nil when nothing was written.
func mergeBody(out, body map[string]any) map[string]any {
	for k, bv := range body {
		if om, ok := out[k].(map[string]any); ok {
			if bm, ok := bv.(map[string]any); ok {
				m := cloneMap(om)
				for bk, b := range bm {
					m[bk] = cloneValue(b)
				}
				out[k] = m
				continue
			}
		}
		out[k] = cloneValue(bv)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneMap(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneValue(e)
		}
		return out
	case []string:
		return append([]string(nil), x...)
	}
	return v
}

func intOf(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}
