package streamprop

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// This file holds the request generator shared by the per-adapter reasoning
// isolation property tests (Property 5 of reasoning-timeline-parity).

// ReasoningOptionKeys are the option keys any provider family reads as
// reasoning settings. GenOptions draws them next to plain keys so the tests
// cover callers that set the same keys the Reasoning_Mapper writes.
var ReasoningOptionKeys = []string{"thinking", "reasoning", "reasoning_effort", "reasoning_summary", "thinkingConfig"}

// plainOptionKeys are option keys no family treats as reasoning. Keys with
// validation (for example the Bedrock guardrail) are left out so every
// drawn request builds.
var plainOptionKeys = []string{"temperature", "top_k", "topK", "topP", "x_custom", "effort"}

var efforts = []string{"low", "medium", "high"}

// optionValue draws a JSON-friendly value for an option key.
func optionValue(t *rapid.T, key, label string) any {
	switch key {
	case "thinking":
		th := map[string]any{"type": rapid.SampledFrom([]string{"enabled", "disabled", "adaptive"}).Draw(t, label+".type")}
		if rapid.Bool().Draw(t, label+".hasBudget") {
			bk := rapid.SampledFrom([]string{"budget_tokens", "budgetTokens"}).Draw(t, label+".budgetKey")
			th[bk] = rapid.IntRange(0, 40000).Draw(t, label+".budget")
		}
		return th
	case "reasoning":
		r := map[string]any{"effort": rapid.SampledFrom(efforts).Draw(t, label+".effort")}
		if rapid.Bool().Draw(t, label+".hasSummary") {
			r["summary"] = rapid.SampledFrom([]string{"auto", "detailed", "concise"}).Draw(t, label+".summary")
		}
		return r
	case "reasoning_effort", "effort":
		return rapid.SampledFrom(efforts).Draw(t, label+".effort")
	case "reasoning_summary":
		return rapid.SampledFrom([]string{"auto", "detailed"}).Draw(t, label+".summary")
	case "thinkingConfig":
		tc := map[string]any{}
		if rapid.Bool().Draw(t, label+".hasInclude") {
			tc["includeThoughts"] = rapid.Bool().Draw(t, label+".include")
		}
		if rapid.Bool().Draw(t, label+".hasBudget") {
			tc["thinkingBudget"] = rapid.IntRange(0, 40000).Draw(t, label+".budget")
		}
		return tc
	case "temperature", "topP":
		return float64(rapid.IntRange(0, 100).Draw(t, label+".n")) / 100
	case "top_k", "topK":
		return rapid.IntRange(1, 100).Draw(t, label+".n")
	}
	return rapid.StringMatching(`[a-z]{0,8}`).Draw(t, label+".s")
}

// GenOptions draws an options map, nil or empty sometimes, that mixes plain
// keys with ReasoningOptionKeys.
func GenOptions(t *rapid.T, label string) map[string]any {
	if rapid.IntRange(0, 4).Draw(t, label+".nil") == 0 {
		return nil
	}
	keys := append(append([]string{}, plainOptionKeys...), ReasoningOptionKeys...)
	n := rapid.IntRange(0, 4).Draw(t, label+".n")
	opts := map[string]any{}
	for i := range n {
		l := label + "[" + strconv.Itoa(i) + "]"
		k := rapid.SampledFrom(keys).Draw(t, l+".key")
		opts[k] = optionValue(t, k, l)
	}
	return opts
}

// GenEffort draws an active effort: low, medium or high.
func GenEffort(t *rapid.T, label string) provider.Effort {
	return provider.Effort(rapid.SampledFrom(efforts).Draw(t, label))
}

func genText(t *rapid.T, label string) string {
	return rapid.SampledFrom([]string{"", " ", "hello", "naïve 漢字 ✓", "line1\nline2"}).Draw(t, label)
}

func genCall(t *rapid.T, label string, i int) provider.ToolCall {
	args := map[string]any{}
	if rapid.Bool().Draw(t, label+".hasArg") {
		args["path"] = rapid.StringMatching(`[a-z/]{1,10}`).Draw(t, label+".path")
	}
	raw, _ := json.Marshal(args)
	if rapid.IntRange(0, 5).Draw(t, label+".emptyArgs") == 0 {
		raw = nil
	}
	return provider.ToolCall{
		ID:        "call_" + strconv.Itoa(i),
		Name:      rapid.SampledFrom([]string{"read", "write", "bash"}).Draw(t, label+".name"),
		Arguments: raw,
	}
}

// genBlocks draws ordered assistant content, thinking blocks included.
func genBlocks(t *rapid.T, label string, calls []provider.ToolCall) []provider.Block {
	n := rapid.IntRange(0, 4).Draw(t, label+".n")
	var bs []provider.Block
	for i := range n {
		l := label + "[" + strconv.Itoa(i) + "]"
		switch rapid.SampledFrom([]provider.BlockKind{provider.BlockThinking, provider.BlockRedacted, provider.BlockText, provider.BlockToolUse}).Draw(t, l+".kind") {
		case provider.BlockThinking:
			bs = append(bs, provider.Block{Kind: provider.BlockThinking, Text: genText(t, l+".text"),
				Signature: rapid.StringMatching(`[A-Za-z0-9+/=]{0,12}`).Draw(t, l+".sig")})
		case provider.BlockRedacted:
			bs = append(bs, provider.Block{Kind: provider.BlockRedacted, Data: rapid.StringMatching(`[A-Za-z0-9+/=]{1,12}`).Draw(t, l+".data")})
		case provider.BlockText:
			bs = append(bs, provider.Block{Kind: provider.BlockText, Text: genText(t, l+".text")})
		case provider.BlockToolUse:
			if len(calls) > 0 {
				c := calls[rapid.IntRange(0, len(calls)-1).Draw(t, l+".call")]
				bs = append(bs, provider.Block{Kind: provider.BlockToolUse, Call: &c})
			}
		}
	}
	return bs
}

// GenRequest draws a request with no reasoning effort for one of models:
// random system prompts, user, assistant (with Blocks) and tool result
// messages, tools, tool choice, MaxOut, cache plan and Options. MaxOut is 0
// sometimes and otherwise spans both sides of the reasoning budget limits.
func GenRequest(t *rapid.T, models []string) provider.Request {
	req := provider.Request{Model: rapid.SampledFrom(models).Draw(t, "model")}
	for i := range rapid.IntRange(0, 2).Draw(t, "nsys") {
		req.System = append(req.System, genText(t, "sys["+strconv.Itoa(i)+"]"))
	}
	calls := 0
	var pending []provider.ToolCall
	for i := range rapid.IntRange(0, 6).Draw(t, "nmsg") {
		l := "msg[" + strconv.Itoa(i) + "]"
		switch rapid.SampledFrom([]provider.Role{provider.RoleUser, provider.RoleAssistant, provider.RoleToolResult}).Draw(t, l+".role") {
		case provider.RoleUser:
			m := provider.Message{Role: provider.RoleUser, Text: genText(t, l+".text")}
			if rapid.IntRange(0, 4).Draw(t, l+".hasImage") == 0 {
				m.Images = []provider.Image{{MediaType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}}}
			}
			req.Messages = append(req.Messages, m)
		case provider.RoleAssistant:
			m := provider.Message{Role: provider.RoleAssistant, Text: genText(t, l+".text")}
			for j := range rapid.IntRange(0, 2).Draw(t, l+".ncall") {
				m.ToolCalls = append(m.ToolCalls, genCall(t, l+".call["+strconv.Itoa(j)+"]", calls))
				calls++
			}
			m.Blocks = genBlocks(t, l+".blocks", m.ToolCalls)
			pending = append(pending, m.ToolCalls...)
			req.Messages = append(req.Messages, m)
		case provider.RoleToolResult:
			id := "call_orphan"
			if len(pending) > 0 {
				id = pending[0].ID
				pending = pending[1:]
			}
			req.Messages = append(req.Messages, provider.Message{Role: provider.RoleToolResult, ToolCallID: id,
				Text: genText(t, l+".text"), IsError: rapid.Bool().Draw(t, l+".isError")})
		}
	}
	for i := range rapid.IntRange(0, 2).Draw(t, "ntool") {
		ts := provider.ToolSpec{Name: "tool" + strconv.Itoa(i), Description: genText(t, "tool.desc")}
		if rapid.Bool().Draw(t, "tool.hasSchema") {
			ts.Schema = map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}}
		}
		req.Tools = append(req.Tools, ts)
	}
	if rapid.Bool().Draw(t, "toolChoiceNone") {
		req.ToolChoice = provider.ToolChoiceNone
	}
	req.MaxOut = rapid.SampledFrom([]int{0, 0, 1, 512, 1024, 1025, 2048, 4096, 8192, 32000, 64000}).Draw(t, "maxOut")
	req.Cache = provider.CachePlan{
		Off:      rapid.Bool().Draw(t, "cache.off"),
		Key:      rapid.SampledFrom([]string{"", "ses_1"}).Draw(t, "cache.key"),
		TailMsgs: rapid.IntRange(0, 2).Draw(t, "cache.tail"),
	}
	req.Options = GenOptions(t, "req.options")
	return req
}

// WithoutBlocks returns a copy of req whose messages carry no Blocks.
func WithoutBlocks(req provider.Request) provider.Request {
	msgs := make([]provider.Message, len(req.Messages))
	for i, m := range req.Messages {
		m.Blocks = nil
		msgs[i] = m
	}
	req.Messages = msgs
	return req
}

// JSONValue round trips v through JSON so bodies built from typed structs
// and from maps compare with reflect.DeepEqual.
func JSONValue(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return out
}

// HasAny reports whether any of maps holds any of keys.
func HasAny(keys []string, maps ...map[string]any) bool {
	for _, m := range maps {
		for _, k := range keys {
			if _, ok := m[k]; ok {
				return true
			}
		}
	}
	return false
}

// CheckOnlyKeys fails t unless active equals base except at the dot paths of
// want, where active holds JSONValue(want[path]), or nothing when that value
// is nil. base and active are JSON values (see JSONValue). Parent objects
// left empty by removing a path are dropped from both sides before they are
// compared, so a key that only the reasoning options create also passes.
func CheckOnlyKeys(t *rapid.T, base, active any, want map[string]any) {
	b, a := JSONValue(base), JSONValue(active)
	for path, w := range want {
		keys := strings.Split(path, ".")
		got, ok := lookup(a, keys)
		if w == nil {
			if ok {
				t.Fatalf("%s = %v, want absent", path, got)
			}
		} else if wj := JSONValue(w); !ok || !reflect.DeepEqual(got, wj) {
			t.Fatalf("%s = %v (present %v), want %v", path, got, ok, wj)
		}
		remove(b, keys)
		remove(a, keys)
	}
	if !reflect.DeepEqual(b, a) {
		t.Fatalf("non-reasoning fields changed:\nbase   %v\nactive %v", b, a)
	}
}

func lookup(v any, keys []string) (any, bool) {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = m[k]; !ok {
			return nil, false
		}
	}
	return v, true
}

// remove deletes the path from v and drops parents it leaves empty.
func remove(v any, keys []string) {
	m, ok := v.(map[string]any)
	if !ok || len(keys) == 0 {
		return
	}
	if len(keys) == 1 {
		delete(m, keys[0])
		return
	}
	child, ok := m[keys[0]]
	if !ok {
		return
	}
	remove(child, keys[1:])
	if cm, ok := child.(map[string]any); ok && len(cm) == 0 {
		delete(m, keys[0])
	}
}
