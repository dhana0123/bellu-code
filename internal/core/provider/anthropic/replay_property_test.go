package anthropic

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// replayItem is one stored part of an assistant message, in stored order.
type replayItem struct {
	kind string // text, tool, signed, unsigned, redacted
	text string
	sig  string
	data string
	call provider.ToolCall
}

// genReplayHistory draws assistant messages from the current provider and
// model, each a random ordered mix of parts (reasoning-only messages
// included). Messages are built the way agent.appendAssistant builds them:
// Text and ToolCalls from the visible parts, Blocks in stored order.
func genReplayHistory(t *rapid.T) ([]provider.Message, [][]replayItem) {
	var msgs []provider.Message
	var stored [][]replayItem
	n := rapid.IntRange(1, 4).Draw(t, "messages")
	calls := 0
	for i := range n {
		msgs = append(msgs, provider.Message{Role: provider.RoleUser, Text: fmt.Sprintf("q%d", i)})
		var items []replayItem
		var texts []string
		var tcs []provider.ToolCall
		var blocks []provider.Block
		for j := range rapid.IntRange(0, 6).Draw(t, "parts") {
			label := fmt.Sprintf("m%d.p%d", i, j)
			it := replayItem{kind: rapid.SampledFrom([]string{"text", "tool", "signed", "unsigned", "redacted"}).Draw(t, label)}
			switch it.kind {
			case "text":
				it.text = "t" + rapid.String().Draw(t, label+".text")
				texts = append(texts, it.text)
				blocks = append(blocks, provider.Block{Kind: provider.BlockText, Text: it.text})
			case "tool":
				calls++
				it.call = provider.ToolCall{ID: fmt.Sprintf("call_%d", calls), Name: "read", Arguments: []byte(`{"path":"a"}`)}
				call := it.call
				tcs = append(tcs, call)
				blocks = append(blocks, provider.Block{Kind: provider.BlockToolUse, Call: &call})
			case "signed":
				it.text = rapid.String().Draw(t, label+".thinking")
				it.sig = rapid.StringMatching(`[A-Za-z0-9+/=]{1,40}`).Draw(t, label+".sig")
				blocks = append(blocks, provider.Block{Kind: provider.BlockThinking, Text: it.text, Signature: it.sig})
			case "unsigned":
				// appendAssistant never turns unsigned reasoning into a Block.
				it.text = rapid.String().Draw(t, label+".thinking")
			case "redacted":
				it.data = rapid.StringMatching(`[A-Za-z0-9+/=]{1,40}`).Draw(t, label+".data")
				blocks = append(blocks, provider.Block{Kind: provider.BlockRedacted, Data: it.data})
			}
			items = append(items, it)
		}
		msgs = append(msgs, provider.Message{Role: provider.RoleAssistant, Text: strings.Join(texts, "\n"), ToolCalls: tcs, Blocks: blocks})
		for _, c := range tcs {
			msgs = append(msgs, provider.Message{Role: provider.RoleToolResult, ToolCallID: c.ID, Text: "ok"})
		}
		if len(texts) > 0 || len(tcs) > 0 {
			stored = append(stored, items)
		}
	}
	return msgs, stored
}

// wantReplay is the expected assistant content for items with thinking on:
// the stored order when a signed or redacted part exists, else the content
// built before this feature (joined text, then tool calls).
func wantReplay(items []replayItem) []any {
	var out []block
	if !hasSecret(items) {
		var texts []string
		var tools []block
		for _, it := range items {
			switch it.kind {
			case "text":
				texts = append(texts, it.text)
			case "tool":
				tools = append(tools, toolUse(it.call))
			}
		}
		if len(texts) > 0 {
			out = append(out, block{"type": "text", "text": strings.Join(texts, "\n")})
		}
		items, out = nil, append(out, tools...)
	}
	for _, it := range items {
		switch it.kind {
		case "text":
			out = append(out, block{"type": "text", "text": it.text})
		case "tool":
			out = append(out, toolUse(it.call))
		case "signed":
			out = append(out, block{"type": "thinking", "thinking": it.text, "signature": it.sig})
		case "redacted":
			out = append(out, block{"type": "redacted_thinking", "data": it.data})
		}
	}
	var v []any
	raw, _ := json.Marshal(out)
	_ = json.Unmarshal(raw, &v)
	return v
}

func hasSecret(items []replayItem) bool {
	for _, it := range items {
		if it.kind == "signed" || it.kind == "redacted" {
			return true
		}
	}
	return false
}

// assistantContents is the content of every assistant message in body.
func assistantContents(t *rapid.T, body map[string]any) [][]any {
	raw, err := json.Marshal(body["messages"])
	if err != nil {
		t.Fatal(err)
	}
	var msgs []map[string]any
	if err := json.Unmarshal(raw, &msgs); err != nil {
		t.Fatal(err)
	}
	var out [][]any
	for _, m := range msgs {
		if m["role"] == "assistant" {
			out = append(out, m["content"].([]any))
		}
	}
	return out
}

func hasThinkingBlock(body map[string]any) bool {
	raw, _ := json.Marshal(body["messages"])
	return strings.Contains(string(raw), `"type":"thinking"`) || strings.Contains(string(raw), `"type":"redacted_thinking"`)
}

// Feature: reasoning-timeline-parity, Property 10: Signed thinking replay preserves blocks
//
// **Validates: Requirements 6.1, 6.2, 6.3, 6.4, 6.6, 6.8**
func TestPropertySignedThinkingReplay(t *testing.T) {
	p := New(Config{})
	rapid.Check(t, func(t *rapid.T) {
		msgs, stored := genReplayHistory(t)
		req := provider.Request{Model: "claude-sonnet-4-5", Messages: msgs, Cache: provider.CachePlan{Off: true}}
		if rapid.Bool().Draw(t, "thinking") {
			req.Reasoning = rapid.SampledFrom([]provider.Effort{provider.EffortLow, provider.EffortMedium, provider.EffortHigh}).Draw(t, "effort")
			req.MaxOut = rapid.IntRange(1025, 64000).Draw(t, "max")
			got := assistantContents(t, p.buildBody(req))
			if len(got) != len(stored) {
				t.Fatalf("assistant messages = %d, want %d (messages without text or tool call must be absent)", len(got), len(stored))
			}
			for i, items := range stored {
				if want := wantReplay(items); !reflect.DeepEqual(got[i], want) {
					t.Fatalf("assistant %d content:\n got %v\nwant %v", i, got[i], want)
				}
			}
			return
		}
		// Thinking off: effort off or unset, or max_tokens leaves no budget.
		switch rapid.IntRange(0, 2).Draw(t, "off") {
		case 0:
			req.Reasoning, req.MaxOut = provider.EffortOff, rapid.IntRange(0, 64000).Draw(t, "max")
		case 1:
			req.MaxOut = rapid.IntRange(0, 64000).Draw(t, "max")
		default:
			req.Reasoning = rapid.SampledFrom([]provider.Effort{provider.EffortLow, provider.EffortMedium, provider.EffortHigh}).Draw(t, "effort")
			req.MaxOut = rapid.IntRange(1, 1024).Draw(t, "max")
		}
		body := p.buildBody(req)
		if hasThinkingBlock(body) {
			t.Fatalf("thinking block sent with thinking off: %v", body["messages"])
		}
		blank := req
		blank.Messages = append([]provider.Message(nil), req.Messages...)
		for i := range blank.Messages {
			blank.Messages[i].Blocks = nil
		}
		if want := p.buildBody(blank); !reflect.DeepEqual(body, want) {
			t.Fatalf("Blocks changed the body with thinking off:\n got %v\nwant %v", body, want)
		}
	})
}
