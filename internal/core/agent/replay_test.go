package agent

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func reasoningPart(text, sig string) session.Part {
	d, _ := json.Marshal(map[string]any{"text": text, "time_start": 1, "time_end": 2})
	p := session.Part{Type: session.PartReasoning, Data: d}
	if sig != "" {
		p.Secret = &session.PartSecret{Signature: sig}
	}
	return p
}

func redactedPart(data string) session.Part {
	d, _ := json.Marshal(map[string]any{"text": "", "redacted": true, "time_start": 1, "time_end": 1})
	return session.Part{Type: session.PartReasoning, Data: d, Secret: &session.PartSecret{RedactedData: data}}
}

func toolPart(callID string) session.Part {
	d, _ := json.Marshal(map[string]any{"tool": "read", "input": map[string]string{"path": "a"}, "status": "completed", "output": "ok"})
	return session.Part{Type: session.PartTool, CallID: callID, Data: d}
}

func assistantMsg(prov, model string, parts ...session.Part) session.MessageWithParts {
	return session.MessageWithParts{
		Message: session.Message{ID: "a", Role: session.RoleAssistant, ProviderID: prov, ModelID: model},
		Parts:   parts,
	}
}

// Same provider and model: blocks follow stored part order, signed and
// redacted reasoning included, unsigned reasoning left out; Text and
// ToolCalls are unchanged.
func TestAppendAssistantReplaysSignedThinkingInOrder(t *testing.T) {
	m := assistantMsg("anthropic", "claude",
		reasoningPart("think ✓ 1", "sig1"),
		textPart("hello"),
		reasoningPart("unsigned", ""),
		redactedPart("REDACTED=="),
		toolPart("c1"),
		reasoningPart("think 2", "sig2"),
		textPart("bye"),
	)
	out := appendAssistant(nil, m, "anthropic", "claude")
	if len(out) != 2 {
		t.Fatalf("got %d messages, want assistant + tool result", len(out))
	}
	a := out[0]
	if a.Text != "hello\nbye" || len(a.ToolCalls) != 1 || a.ToolCalls[0].ID != "c1" {
		t.Fatalf("Text/ToolCalls changed: %+v", a)
	}
	call := a.ToolCalls[0]
	want := []provider.Block{
		{Kind: provider.BlockThinking, Text: "think ✓ 1", Signature: "sig1"},
		{Kind: provider.BlockText, Text: "hello"},
		{Kind: provider.BlockRedacted, Data: "REDACTED=="},
		{Kind: provider.BlockToolUse, Call: &call},
		{Kind: provider.BlockThinking, Text: "think 2", Signature: "sig2"},
		{Kind: provider.BlockText, Text: "bye"},
	}
	if !reflect.DeepEqual(a.Blocks, want) {
		t.Fatalf("blocks = %+v\nwant     %+v", a.Blocks, want)
	}
}

// A different provider or model keeps text and tool_use blocks only, and
// Text/ToolCalls equal the same-model result.
func TestAppendAssistantNoReplayAcrossModels(t *testing.T) {
	parts := []session.Part{reasoningPart("t", "sig"), textPart("hi"), redactedPart("R"), toolPart("c1")}
	same := appendAssistant(nil, assistantMsg("anthropic", "claude", parts...), "anthropic", "claude")
	for _, cur := range [][2]string{{"bedrock", "claude"}, {"anthropic", "other"}, {"", ""}} {
		out := appendAssistant(nil, assistantMsg("anthropic", "claude", parts...), cur[0], cur[1])
		a := out[0]
		if a.Text != same[0].Text || !reflect.DeepEqual(a.ToolCalls, same[0].ToolCalls) {
			t.Fatalf("%v: Text/ToolCalls differ: %+v", cur, a)
		}
		if len(a.Blocks) != 2 || a.Blocks[0].Kind != provider.BlockText || a.Blocks[1].Kind != provider.BlockToolUse {
			t.Fatalf("%v: blocks = %+v", cur, a.Blocks)
		}
	}
}

// A message with only reasoning parts is dropped whole (Req 6.8).
func TestAppendAssistantReasoningOnlyDropped(t *testing.T) {
	m := assistantMsg("anthropic", "claude", reasoningPart("t", "sig"), redactedPart("R"))
	if out := appendAssistant(nil, m, "anthropic", "claude"); len(out) != 0 {
		t.Fatalf("got %+v, want nothing", out)
	}
}

// BuildRequest takes the provider and model from in.Model.
func TestBuildRequestReplaysForRequestModel(t *testing.T) {
	hist := []session.MessageWithParts{
		{Message: session.Message{ID: "u", Role: session.RoleUser}, Parts: []session.Part{textPart("q")}},
		assistantMsg("anthropic", "claude", reasoningPart("t", "sig"), textPart("a")),
		{Message: session.Message{ID: "u2", Role: session.RoleUser}, Parts: []session.Part{textPart("q2")}},
	}
	for model, wantBlocks := range map[string]int{"anthropic/claude": 2, "openai/gpt": 1} {
		req, err := BuildRequest(RequestInput{Model: model, History: hist})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(req.Messages[1].Blocks); got != wantBlocks {
			t.Fatalf("%s: %d blocks, want %d: %+v", model, got, wantBlocks, req.Messages[1].Blocks)
		}
	}
}
