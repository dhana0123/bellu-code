package agent

import (
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func specNames(ts []provider.ToolSpec) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.Name)
	}
	return out
}

func TestFilterToolsOrder(t *testing.T) {
	in := []provider.ToolSpec{
		{Name: "srv_b"}, {Name: "shell"}, {Name: "srv_a"}, {Name: "read"},
		{Name: "subagent"}, {Name: "grep"}, {Name: "read", Description: "dup"},
	}
	got := FilterTools(Agent{}, in)
	want := []string{"read", "grep", "shell", "subagent", "srv_a", "srv_b"}
	if !reflect.DeepEqual(specNames(got), want) {
		t.Fatalf("tools = %v, want %v", specNames(got), want)
	}
	if got[0].Description != "" {
		t.Fatal("the first spec of a name must win")
	}
	// Any input order gives the same list.
	rev := make([]provider.ToolSpec, len(in)-1)
	for i := range rev {
		rev[i] = in[len(in)-2-i]
	}
	if !reflect.DeepEqual(FilterTools(Agent{}, rev), got) {
		t.Fatal("order depends on the input order")
	}
}

func TestBuildRequestSystemOrder(t *testing.T) {
	hist := []session.MessageWithParts{mk("u1", "user", textPart("hi"))}
	files := []InstructionFile{{Path: "/a/AGENTS.md", Content: "A"}, {Path: "/b/AGENTS.md", Content: "B"}}
	a := Agent{Prompt: "P"}

	req, err := BuildRequest(RequestInput{Agent: a, Instructions: files, History: hist})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"P", "Instructions from: /a/AGENTS.md\nA\n\nInstructions from: /b/AGENTS.md\nB"}
	if !reflect.DeepEqual(req.System, want) {
		t.Fatalf("system = %q", req.System)
	}

	// A stored baseline replaces the current files.
	req, _ = BuildRequest(RequestInput{Agent: a, Instructions: files, Baseline: "BASE", History: hist})
	if !reflect.DeepEqual(req.System, []string{"P", "BASE"}) {
		t.Fatalf("system with baseline = %q", req.System)
	}

	// No instructions: only the prompt, no empty blocks.
	req, _ = BuildRequest(RequestInput{Agent: a, History: hist})
	if !reflect.DeepEqual(req.System, []string{"P"}) {
		t.Fatalf("system without instructions = %q", req.System)
	}
}

// A later step with more history (a synthetic message, an instruction
// update, a tool round) and tools offered in another order keeps the
// system blocks and the tool list unchanged.
func TestBuildRequestStablePrefix(t *testing.T) {
	a := Agent{Prompt: "P"}
	files := []InstructionFile{{Path: "/a/AGENTS.md", Content: "A"}}
	tools := []provider.ToolSpec{{Name: "mcp_z"}, {Name: "edit"}, {Name: "read"}, {Name: "mcp_a"}}
	hist := []session.MessageWithParts{mk("u1", "user", textPart("hi"))}
	first, err := BuildRequest(RequestInput{Agent: a, Instructions: files, History: hist, Tools: tools})
	if err != nil {
		t.Fatal(err)
	}

	synth := mk("u2", "user", textPart("AGENTS.md changed: B"))
	synth.Message.Synthetic = true
	hist = append(hist,
		mk("a1", "assistant", part("tool", "c1", `{"tool":"read","input":{},"status":"completed","output":"x"}`)),
		synth,
		mk("u3", "user", textPart("go on")),
	)
	shuffled := []provider.ToolSpec{tools[3], tools[1], tools[0], tools[2]}
	second, err := BuildRequest(RequestInput{Agent: a, Instructions: files, History: hist, Tools: shuffled})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.System, second.System) || !reflect.DeepEqual(first.Tools, second.Tools) {
		t.Fatalf("prefix changed:\n%q %v\n%q %v", first.System, specNames(first.Tools), second.System, specNames(second.Tools))
	}
	if !reflect.DeepEqual(specNames(second.Tools), []string{"read", "edit", "mcp_a", "mcp_z"}) {
		t.Fatalf("tools = %v", specNames(second.Tools))
	}
	// The synthetic message is in the history.
	found := false
	for _, m := range second.Messages {
		if m.Role == provider.RoleUser && m.Text == "AGENTS.md changed: B" {
			found = true
		}
	}
	if !found {
		t.Fatalf("synthetic message missing: %+v", second.Messages)
	}
}
