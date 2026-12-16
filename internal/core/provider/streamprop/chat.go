package streamprop

import (
	"encoding/json"
	"strings"
)

// Frame renders one SSE data frame.
func Frame(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return "data: " + string(b) + "\n\n"
}

type m = map[string]any

// ChatWire encodes s as OpenAI-compatible chat completions chunks. The script
// must have been drawn with toolsLast. It returns the stream and the length of
// the prefix that ends just before the finish chunk.
func ChatWire(s Script) (full string, beforeFinish string) {
	var b strings.Builder
	delta := func(d m) {
		b.WriteString(Frame(m{"choices": []any{m{"delta": d}}}))
	}
	idx := 0
	for _, it := range s.Items {
		switch it.Kind {
		case Text:
			for _, c := range it.Chunks {
				delta(m{"content": c})
			}
		case Reasoning:
			for _, c := range it.Chunks {
				delta(m{"reasoning_content": c})
			}
		case Tool:
			for i, f := range it.Frags {
				call := m{"index": idx, "function": m{"arguments": f}}
				if i == 0 {
					call["id"] = it.ID
					call["function"] = m{"name": it.Name, "arguments": f}
				}
				delta(m{"tool_calls": []any{call}})
			}
			idx++
		}
	}
	beforeFinish = b.String()
	reason := "stop"
	if s.HasTool() {
		reason = "tool_calls"
	}
	b.WriteString(Frame(m{"choices": []any{m{"delta": m{}, "finish_reason": reason}}}))
	b.WriteString(Frame(m{"choices": []any{}, "usage": m{"prompt_tokens": s.In, "completion_tokens": s.Out}}))
	b.WriteString("data: [DONE]\n\n")
	return b.String(), beforeFinish
}
