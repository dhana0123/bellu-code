package openaicompat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// streamLines serves lines as an SSE stream and returns the parts streamed
// for a request to a provider built from cfg.
func streamLines(t *rapid.T, cfg Config, lines []string) []provider.Part {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, l := range lines {
			fmt.Fprintf(w, "data: %s\n\n", l)
		}
	}))
	defer srv.Close()
	cfg.BaseURL = srv.URL
	req := provider.Request{Model: "m", Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}}
	var parts []provider.Part
	for part, err := range New(cfg).Stream(context.Background(), req) {
		if err != nil {
			t.Fatalf("stream: %v", err)
		}
		parts = append(parts, part)
	}
	return parts
}

func chunkLine(delta map[string]any) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta}}})
	return string(b)
}

const finishLine = `{"choices":[{"delta":{},"finish_reason":"stop"}]}`

var genReasoningText = rapid.StringMatching(`[a-zA-Z0-9 .,]{1,12}`)

// Feature: adaptive-model-layer, Property 18: Reasoning is read from every accepted field
//
// **Validates: Requirements 7.1**
func TestPropertyReasoningReadFromEveryField(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 8).Draw(t, "chunks")
		var lines, want []string
		for i := 0; i < n; i++ {
			text := genReasoningText.Draw(t, "text")
			switch rapid.SampledFrom([]string{"reasoning_content", "reasoning", "reasoning_text", "text", "summary", "scalar_and_details"}).Draw(t, "kind") {
			case "reasoning_content", "reasoning", "reasoning_text":
				kind := rapid.SampledFrom([]string{"reasoning_content", "reasoning", "reasoning_text"}).Draw(t, "field")
				lines = append(lines, chunkLine(map[string]any{kind: text}))
			case "text":
				lines = append(lines, chunkLine(map[string]any{"reasoning_details": []any{
					map[string]any{"type": "reasoning.text", "text": text, "index": 0}}}))
			case "summary":
				lines = append(lines, chunkLine(map[string]any{"reasoning_details": []any{
					map[string]any{"type": "reasoning.summary", "summary": text, "index": 0}}}))
			case "scalar_and_details":
				// The scalar field wins; the details only carry replay data.
				lines = append(lines, chunkLine(map[string]any{"reasoning_content": text, "reasoning_details": []any{
					map[string]any{"type": "reasoning.text", "text": "ignored", "index": 0}}}))
			}
			want = append(want, text)
		}
		lines = append(lines, finishLine)
		var got []string
		for _, p := range streamLines(t, Config{ID: "openrouter"}, lines) {
			if d, ok := p.(provider.ReasoningDelta); ok {
				got = append(got, d.Text)
			}
		}
		if strings.Join(got, "") != strings.Join(want, "") || !reflect.DeepEqual(got, want) {
			t.Fatalf("deltas %q, want %q", got, want)
		}
	})
}

// Feature: adaptive-model-layer, Property 19: Reasoning replay follows the declared field
//
// **Validates: Requirements 7.2, 7.3, 7.5**
func TestPropertyReasoningReplayFollowsField(t *testing.T) {
	reasoningKeys := []string{fieldReasoningContent, fieldReasoning, fieldReasoningText, fieldReasoningDetails, "my_reasoning"}
	rapid.Check(t, func(t *rapid.T) {
		field := rapid.SampledFrom([]string{"", fieldReasoningContent, fieldReasoning, fieldReasoningText, "my_reasoning"}).Draw(t, "field")
		effort := rapid.SampledFrom([]provider.Effort{provider.EffortNone, provider.EffortLow, provider.EffortMedium, provider.EffortHigh}).Draw(t, "effort")
		viaInfo := rapid.Bool().Draw(t, "viaInfo")

		type turn struct {
			blocks []provider.Block
			want   string
			has    bool
		}
		n := rapid.IntRange(1, 5).Draw(t, "assistants")
		turns := make([]turn, n)
		msgs := []provider.Message{{Role: provider.RoleUser, Text: "q"}}
		for i := range turns {
			var tr turn
			for _, txt := range rapid.SliceOfN(genReasoningText, 0, 3).Draw(t, "blocks") {
				tr.blocks = append(tr.blocks, provider.Block{Kind: provider.BlockThinking, Text: txt, Signature: "sig-" + txt})
				tr.want += txt
				tr.has = true
			}
			if rapid.Bool().Draw(t, "textBlock") {
				tr.blocks = append(tr.blocks, provider.Block{Kind: provider.BlockText, Text: "x"})
			}
			turns[i] = tr
			msgs = append(msgs,
				provider.Message{Role: provider.RoleAssistant, Text: "a", Blocks: tr.blocks},
				provider.Message{Role: provider.RoleUser, Text: "next"})
		}
		cfg := Config{BaseURL: "http://localhost"}
		req := provider.Request{Model: "m", Reasoning: effort, Messages: msgs}
		if viaInfo {
			req.Info = &provider.ModelInfo{ID: "m", ReasoningField: field}
		} else {
			cfg.Compat.ReasoningField = field
		}
		raw, err := json.Marshal(New(cfg).buildBody(req)["messages"])
		if err != nil {
			t.Fatal(err)
		}
		var wire []map[string]any
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		ai := 0
		for _, m := range wire {
			role := m["role"]
			if role != "assistant" {
				for _, k := range reasoningKeys {
					if _, ok := m[k]; ok {
						t.Fatalf("%v message carries %s", role, k)
					}
				}
				continue
			}
			tr := turns[ai]
			ai++
			for _, k := range reasoningKeys {
				v, has := m[k]
				if want := tr.has && field != "" && effort != provider.EffortNone && k == field && k != fieldReasoningDetails; want {
					if !has || v != tr.want {
						t.Fatalf("assistant %d: %s = %v, want %q", ai-1, k, v, tr.want)
					}
				} else if has {
					t.Fatalf("assistant %d: unexpected %s = %v", ai-1, k, v)
				}
			}
		}
	})
}

// Feature: adaptive-model-layer, Property 20: Reasoning details round trip
//
// **Validates: Requirements 7.4**
func TestPropertyReasoningDetailsRoundTrip(t *testing.T) {
	genOpenRouter := rapid.Custom(func(t *rapid.T) []map[string]any {
		n := rapid.IntRange(1, 6).Draw(t, "entries")
		out := make([]map[string]any, n)
		for i := range out {
			// Strictly increasing indexes keep neighbours from merging.
			e := map[string]any{"index": i}
			switch rapid.SampledFrom([]string{"reasoning.text", "reasoning.summary", "reasoning.encrypted"}).Draw(t, "type") {
			case "reasoning.text":
				e["type"], e["text"] = "reasoning.text", genReasoningText.Draw(t, "text")
				if rapid.Bool().Draw(t, "signed") {
					e["signature"] = genReasoningText.Draw(t, "signature")
					e["format"] = "anthropic-claude-v1"
				}
			case "reasoning.summary":
				e["type"], e["summary"] = "reasoning.summary", genReasoningText.Draw(t, "summary")
			default:
				e["type"], e["data"] = "reasoning.encrypted", genReasoningText.Draw(t, "data")
				e["id"] = fmt.Sprintf("id-%d", i)
			}
			out[i] = e
		}
		return out
	})
	// Kimi entries carry no index; alternating types keep them from merging.
	genKimi := rapid.Custom(func(t *rapid.T) []map[string]any {
		n := rapid.IntRange(1, 6).Draw(t, "entries")
		summary := rapid.Bool().Draw(t, "first")
		out := make([]map[string]any, n)
		for i := range out {
			if summary {
				out[i] = map[string]any{"type": "summary", "summary": genReasoningText.Draw(t, "summary")}
			} else {
				out[i] = map[string]any{"type": "encrypted", "encrypted": genReasoningText.Draw(t, "encrypted")}
			}
			summary = !summary
		}
		return out
	})

	rapid.Check(t, func(t *rapid.T) {
		kimi := rapid.Bool().Draw(t, "kimi")
		entries := genOpenRouter.Draw(t, "openrouter")
		cfg := Config{ID: "openrouter"}
		if kimi {
			entries = genKimi.Draw(t, "kimi")
			cfg = Config{ID: "kimi"}
		}
		var lines []string
		for _, e := range entries {
			lines = append(lines, chunkLine(map[string]any{"reasoning_details": []any{e}}))
		}
		lines = append(lines, finishLine)

		var text, sig string
		for _, p := range streamLines(t, cfg, lines) {
			switch v := p.(type) {
			case provider.ReasoningDelta:
				text += v.Text
			case provider.ReasoningEnd:
				sig = v.Signature
			}
		}
		req := provider.Request{Model: "m", Reasoning: provider.EffortHigh, Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "q"},
			{Role: provider.RoleAssistant, Text: "a", Blocks: []provider.Block{{Kind: provider.BlockThinking, Text: text, Signature: sig}}},
			{Role: provider.RoleUser, Text: "next"},
		}}
		cfg.BaseURL = "http://localhost"
		body, _ := New(cfg).requestBody(req)
		raw, err := json.Marshal(body["messages"])
		if err != nil {
			t.Fatal(err)
		}
		var wire []map[string]any
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		var want any
		wantRaw, _ := json.Marshal(entries)
		_ = json.Unmarshal(wantRaw, &want)
		if got := wire[1]["reasoning_details"]; !reflect.DeepEqual(got, want) {
			t.Fatalf("details changed:\n got %v\nwant %v", got, want)
		}
	})
}
