package openaicompat

// mistralRules applies Mistral's message-order rules: an assistant "Done."
// message goes between a tool result and a following user message, and
// adjacent user messages are merged (strings joined with "\n", otherwise the
// content parts are concatenated).
func mistralRules(msgs []wireMessage) []wireMessage {
	out := make([]wireMessage, 0, len(msgs)+1)
	for _, m := range msgs {
		if m.Role != "user" {
			out = append(out, m)
			continue
		}
		if n := len(out); n > 0 && out[n-1].Role == "tool" {
			out = append(out, wireMessage{Role: "assistant", Content: "Done."})
		}
		if n := len(out); n > 0 && out[n-1].Role == "user" {
			out[n-1].Content = mergeUserContent(out[n-1].Content, m.Content)
			continue
		}
		out = append(out, m)
	}
	return out
}

func mergeUserContent(a, b any) any {
	as, aok := a.(string)
	bs, bok := b.(string)
	if aok && bok {
		return as + "\n" + bs
	}
	return append(userParts(a), userParts(b)...)
}

func userParts(c any) []map[string]any {
	switch v := c.(type) {
	case string:
		return []map[string]any{{"type": "text", "text": v}}
	case []map[string]any:
		return append([]map[string]any(nil), v...)
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, p := range v {
			if m, ok := p.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}
