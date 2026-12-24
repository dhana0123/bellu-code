package variant

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func wireFor(pkg string) func(Variant) map[string]any {
	api := ""
	if s, ok := generatedPackageSpecs[pkg]; ok {
		api = s.api
	} else {
		switch {
		case strings.HasSuffix(pkg, "/messages"):
			api = "messages"
		case strings.HasSuffix(pkg, "/responses"):
			api = "responses"
		case strings.HasSuffix(pkg, "/chat"):
			api = "chat-completions"
		}
	}
	switch api {
	case "messages":
		return AnthropicWire
	case "converse":
		return func(v Variant) map[string]any {
			e, _ := BedrockWire(v)
			return e
		}
	case "generate-content":
		return GoogleWire
	case "responses":
		return ResponsesWire
	case "chat-completions":
		return ChatWire
	}
	return nil
}

func sub(t *testing.T, m map[string]any, k string) map[string]any {
	t.Helper()
	s, ok := m[k].(map[string]any)
	if !ok {
		t.Fatalf("missing %q in %v", k, m)
	}
	return s
}

func TestWireTranslatorsOnGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/opencode_variants.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Models []struct {
			Name  string `json:"name"`
			Input struct {
				Package string `json:"package"`
			} `json:"input"`
			Variants []Variant `json:"variants"`
		}
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, g := range golden.Models {
		wire := wireFor(g.Input.Package)
		if wire == nil {
			continue
		}
		for _, v := range g.Variants {
			ran++
			before, _ := json.Marshal(v)
			got := wire(v)
			after, _ := json.Marshal(v)
			if string(before) != string(after) {
				t.Errorf("%s/%s: input mutated", g.Name, v.ID)
			}
			// Mutating the output must not reach the input either.
			for _, x := range got {
				if m, ok := x.(map[string]any); ok {
					m["__probe"] = true
				}
			}
			after, _ = json.Marshal(v)
			if string(before) != string(after) {
				t.Errorf("%s/%s: output aliases input", g.Name, v.ID)
			}
			check(t, g.Name, v, wire(v))
		}
	}
	if ran == 0 {
		t.Fatal("no golden variants ran")
	}
}

func check(t *testing.T, name string, v Variant, got map[string]any) {
	t.Helper()
	id := name + "/" + v.ID
	switch name {
	case "claude-4.6":
		if v.ID == "high" {
			th := sub(t, got, "thinking")
			if th["type"] != "adaptive" || th["display"] != "summarized" {
				t.Errorf("%s thinking %v", id, th)
			}
			if sub(t, got, "output_config")["effort"] != "high" {
				t.Errorf("%s output_config %v", id, got)
			}
		}
	case "claude-4.5":
		th := sub(t, got, "thinking")
		if th["type"] != "enabled" || th["budget_tokens"] != v.Settings["thinking"].(map[string]any)["budgetTokens"] {
			t.Errorf("%s thinking %v", id, th)
		}
		if _, bad := th["budgetTokens"]; bad {
			t.Errorf("%s kept camelCase key", id)
		}
	case "gemini-3-effort":
		c := sub(t, got, "thinkingConfig")
		if c["includeThoughts"] != true || c["thinkingLevel"] == nil {
			t.Errorf("%s thinkingConfig %v", id, c)
		}
	case "gpt-5-responses":
		r := sub(t, got, "reasoning")
		if r["effort"] != v.Settings["reasoningEffort"] || r["summary"] != "auto" {
			t.Errorf("%s reasoning %v", id, r)
		}
		if !reflect.DeepEqual(got["include"], []any{"reasoning.encrypted_content"}) {
			t.Errorf("%s include %v", id, got["include"])
		}
	case "deepseek":
		if v.ID == "high" || v.ID == "max" {
			if got["reasoning_effort"] != v.Settings["reasoningEffort"] {
				t.Errorf("%s %v", id, got)
			}
			if sub(t, got, "thinking")["type"] != "enabled" {
				t.Errorf("%s %v", id, got)
			}
		}
	case "openrouter-effort":
		if !reflect.DeepEqual(got["reasoning"], v.Settings["reasoning"]) {
			t.Errorf("%s reasoning %v", id, got)
		}
	case "bedrock-claude-4.5":
		extra, budget := BedrockWire(v)
		if budget == 0 || intOf(extra["thinking"].(map[string]any)["budget_tokens"]) != budget {
			t.Errorf("%s extra %v budget %d", id, extra, budget)
		}
	case "bedrock-nova-2":
		if sub(t, got, "reasoningConfig")["type"] == nil {
			t.Errorf("%s %v", id, got)
		}
	case "alibaba-chat":
		if v.Settings["thinkingBudget"] != nil && got["thinking_budget"] != v.Settings["thinkingBudget"] {
			t.Errorf("%s %v", id, got)
		}
	}
}

func TestMerge(t *testing.T) {
	if Merge(nil, map[string]any{"a": 1}) {
		t.Error("nil body reports written")
	}
	b := map[string]any{"a": 1}
	if Merge(b, nil) || !Merge(b, map[string]any{"a": 2}) || b["a"] != 2 {
		t.Errorf("merge result %v", b)
	}
}
