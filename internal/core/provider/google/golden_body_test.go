package google

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/golden_body_*.json")

// goldenRequests are requests with no reasoning effort. Their bodies were
// recorded before reasoning effort mapping existed (reasoning-timeline-parity
// task 2.1) and must not change while Request.Reasoning is empty.
func goldenRequests() map[string]provider.Request {
	return map[string]provider.Request{
		"minimal": {Model: "gemini-2.5-flash", Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}}},
		"full": {
			Model:  "gemini-2.5-flash",
			System: []string{"be brief", "", "use tools"},
			Messages: []provider.Message{
				{Role: provider.RoleUser, Text: "look", Images: []provider.Image{{MediaType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}}}},
				{Role: provider.RoleAssistant, Text: "reading", ToolCalls: []provider.ToolCall{
					{ID: "call_1", Name: "read", Arguments: []byte(`{"path":"a.go"}`)},
					{ID: "call_2", Name: "list", Arguments: nil},
				}},
				{Role: provider.RoleToolResult, ToolCallID: "call_1", Text: "package a"},
				{Role: provider.RoleToolResult, ToolCallID: "call_2", Text: "boom", IsError: true},
				{Role: provider.RoleAssistant, Text: "done"},
				{Role: provider.RoleUser, Text: "thanks"},
			},
			Tools: []provider.ToolSpec{
				{Name: "read", Description: "Read a file", Schema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}}},
				{Name: "list"},
			},
			MaxOut:  4096,
			Options: map[string]any{"temperature": 0.5},
		},
		"tool_choice_none_no_cache": {
			Model:      "gemini-2.5-flash",
			Messages:   []provider.Message{{Role: provider.RoleUser, Text: "wrap up"}},
			Tools:      []provider.ToolSpec{{Name: "read", Description: "Read a file"}},
			ToolChoice: provider.ToolChoiceNone,
			Cache:      provider.CachePlan{Off: true},
		},
		"user_reasoning_options": {
			Model:    "gemini-2.5-flash",
			Messages: []provider.Message{{Role: provider.RoleUser, Text: "think"}},
			MaxOut:   16000,
			Options:  map[string]any{"thinkingConfig": map[string]any{"thinkingBudget": 2048, "includeThoughts": true}},
		},
	}
}

// TestGoldenBodies pins the request bodies built with no reasoning effort.
// Run with -update-golden only when an intended non-reasoning change lands.
//
// **Validates: Requirements 3.1**
func TestGoldenBodies(t *testing.T) {
	p := New(Config{Options: map[string]any{"safetySettings": []any{map[string]any{"category": "HARM_CATEGORY_HARASSMENT", "threshold": "BLOCK_NONE"}}}})
	for name, req := range goldenRequests() {
		t.Run(name, func(t *testing.T) {
			got, err := json.MarshalIndent(p.buildBody(req), "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, name, got)
		})
	}
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	got = append(got, '\n')
	path := filepath.Join("testdata", "golden_body_"+name+".json")
	if *updateGolden {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update-golden to record): %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("body for %q differs from %s\n got: %s\nwant: %s", name, path, got, want)
	}
}
