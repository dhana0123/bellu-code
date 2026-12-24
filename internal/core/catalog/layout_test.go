package catalog

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

func fullModel() Model {
	two := 2
	return Model{
		ProviderID: "p", ID: "m", Name: "M", Limit: Limit{Context: 100, Output: 10},
		Cost:         Cost{Input: 1, Output: 2},
		Capabilities: Capabilities{Tools: true, Reasoning: true, Attachment: true, Input: []string{"text", "image"}, Output: []string{"text"}},
		ReleaseDate:  "2025-01-02", Family: "fam", Status: "beta",
		Route:          RouteFields{NPM: "@ai-sdk/x", API: "https://x", Shape: "responses"},
		Supports:       []Support{{Type: "effort", Values: []string{"low"}, HasValues: true}, {Type: "budget_tokens", Min: &two}},
		ReasoningField: "reasoning_content", MaxTokensField: "max_completion_tokens",
	}
}

func TestBundledLayoutRoundTrip(t *testing.T) {
	m := fullModel()
	data, err := json.Marshal(map[string]any{"providers": map[string]any{"p": map[string]any{
		"name": "P", "npm": "n", "api": "a", "env": []string{"K"}, "models": map[string]any{"m": m},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := snap["p"].Models["m"]; !reflect.DeepEqual(got, m) {
		t.Fatalf("round trip differs:\n got %+v\nwant %+v", got, m)
	}
	if p := snap["p"]; p.NPM != "n" || p.API != "a" || len(p.Env) != 1 {
		t.Fatalf("provider fields lost: %+v", p)
	}
}

func TestMergeKeepsNewFields(t *testing.T) {
	m := fullModel()
	snap := Snapshot{"p": {Name: "P", Models: map[string]Model{"m": m}}}
	out := Merge(snap, map[string]config.Provider{"p": {Models: map[string]config.ModelOverride{"m": {Name: "X"}}}})
	want := m
	want.Name = "X"
	if len(out) != 1 || !reflect.DeepEqual(out[0], want) {
		t.Fatalf("got %+v", out)
	}
	out = Merge(snap, map[string]config.Provider{"p": {Models: map[string]config.ModelOverride{"m": {MaxTokensField: "max_tokens"}}}})
	if out[0].MaxTokensField != "max_tokens" || snap["p"].Models["m"].MaxTokensField != "max_completion_tokens" {
		t.Fatal("override not applied or base modified")
	}
}
