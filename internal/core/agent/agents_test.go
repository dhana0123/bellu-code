package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestBuiltinAgents(t *testing.T) {
	b, err := Resolve(config.Config{}, "")
	if err != nil || b.Name != Build {
		t.Fatalf("default: %v %v", b.Name, err)
	}
	if got := b.EnabledTools(DefaultTools); !reflect.DeepEqual(got, DefaultTools) {
		t.Fatalf("build tools: %v", got)
	}
	p, _ := Resolve(config.Config{}, Plan)
	got := p.EnabledTools(append([]string{"srv_x"}, DefaultTools...))
	for _, n := range planDenied {
		for _, g := range got {
			if g == n {
				t.Fatalf("plan has %s", n)
			}
		}
	}
	if len(got) != 1+len(DefaultTools)-len(planDenied) {
		t.Fatalf("plan tools: %v", got)
	}
}

func TestBuiltinSubagents(t *testing.T) {
	cfg := config.Config{}
	var names []string
	for _, a := range Subagents(cfg) {
		names = append(names, a.Name)
	}
	if !reflect.DeepEqual(names, []string{Explore, General, Seek}) {
		t.Fatalf("subagents: %v", names)
	}
	pool := append(append([]string{}, DefaultTools...), "subagent", "srv_x")

	g, _ := Resolve(cfg, General)
	if g.Mode != ModeSubagent || g.Hidden || !g.Builtin || g.Prompt == "" || g.Prompt == prompt(Build) {
		t.Fatalf("general: %+v", g)
	}
	var want []string
	for _, n := range pool {
		if n != "question" && n != "subagent" && n != "task" {
			want = append(want, n)
		}
	}
	if got := g.EnabledTools(pool); !reflect.DeepEqual(got, want) {
		t.Fatalf("general tools: %v", got)
	}

	e, _ := Resolve(cfg, Explore)
	if e.Mode != ModeSubagent || e.Hidden || !e.Builtin || e.Prompt == "" || e.Prompt == g.Prompt {
		t.Fatalf("explore: %+v", e)
	}
	want = []string{"read", "list", "glob", "grep", "shell", "webfetch", "websearch", "findings", "sbom", "graph"}
	if got := e.EnabledTools(pool); !reflect.DeepEqual(got, want) {
		t.Fatalf("explore tools: %v", got)
	}
	for target, act := range map[string]string{
		"/p/main.go":          config.ActionAllow,
		"/p/.env":             config.ActionAsk,
		"/p/.env.local":       config.ActionAsk,
		"/p/.env.example":     config.ActionAllow,
		"/elsewhere/notes.md": config.ActionAllow,
	} {
		if got := permission.Evaluate(nil, e.Permissions, "read", target); got != act {
			t.Errorf("explore read %s: %s, want %s", target, got, act)
		}
	}
	if !permission.OutsideAllowed(nil, e.Permissions, "/elsewhere/notes.md") {
		t.Error("explore cannot read outside the project")
	}
	if permission.OutsideAllowed(nil, g.Permissions, "/elsewhere/notes.md") {
		t.Error("general opens outside paths")
	}

	// Config entries override the built-in fields and rules.
	cfg.Agents = map[string]config.Agent{Explore: {
		Description: "d",
		Permissions: config.Permissions{"write": {Action: config.ActionAllow}},
	}}
	e, _ = Resolve(cfg, Explore)
	if e.Description != "d" || !e.ToolEnabled("write") || e.ToolEnabled("edit") || e.Mode != ModeSubagent {
		t.Fatalf("explore override: %+v", e)
	}
}

func TestConfigAgents(t *testing.T) {
	off := true
	cfg := config.Config{Agents: map[string]config.Agent{
		"plan":   {Disabled: &off},
		"review": {Prompt: "p", Mode: ModeSubagent, Tools: map[string]bool{"shell": false}},
		"build":  {Tools: map[string]bool{"webfetch": false}},
	}}
	if _, err := Resolve(cfg, Plan); err == nil {
		t.Fatal("disabled agent resolved")
	}
	r, _ := Resolve(cfg, "review")
	if r.Prompt != "p" || r.ToolEnabled("shell") || !r.ToolEnabled("read") {
		t.Fatalf("review: %+v", r)
	}
	b, _ := Resolve(cfg, Build)
	if b.ToolEnabled("webfetch") || b.Prompt == "" {
		t.Fatalf("build: %+v", b)
	}
}

func TestDiscoverInstructions(t *testing.T) {
	d := t.TempDir()
	root, sub := filepath.Join(d, "proj"), filepath.Join(d, "proj", "a")
	glob := filepath.Join(d, "global")
	for _, p := range []string{sub, glob} {
		os.MkdirAll(p, 0o755)
	}
	w := func(p, c string) { os.WriteFile(p, []byte(c), 0o644) }
	w(filepath.Join(glob, "AGENTS.md"), "G")
	w(filepath.Join(root, "AGENTS.md"), "R")
	w(filepath.Join(sub, "AGENTS.md"), "S")
	w(filepath.Join(root, "extra.md"), "E")
	got, _ := DiscoverInstructions(InstructionOptions{Start: sub, Root: root, GlobalDir: glob, Configured: []string{"extra.md", "missing.md", "https://x/y"}})
	var c []string
	for _, f := range got {
		c = append(c, f.Content)
	}
	if !reflect.DeepEqual(c, []string{"G", "S", "R", "E"}) {
		t.Fatalf("order: %v", c)
	}
}

func mk(id, role string, parts ...session.Part) session.MessageWithParts {
	return session.MessageWithParts{Message: session.Message{ID: id, Role: role}, Parts: parts}
}
func part(typ, call, data string) session.Part {
	return session.Part{Type: typ, CallID: call, Data: json.RawMessage(data)}
}

func TestBuildRequest(t *testing.T) {
	hist := []session.MessageWithParts{
		mk("m1", "user", part("text", "", `{"text":"old"}`)),
		mk("m2", "assistant", part("text", "", `{"text":"old answer"}`)),
		mk("m3", "assistant", part("compaction", "", `{"summary":"S","through_message_id":"m2"}`)),
		mk("m4", "user", part("text", "", `{"text":"q"}`)),
		mk("m5", "assistant", part("tool", "c1", `{"tool":"read","input":{"p":1},"status":"completed","output":"out"}`)),
		mk("m6", "user", part("text", "", `{"text":"now"}`)),
	}
	tools := []provider.ToolSpec{{Name: "read"}, {Name: "write"}, {Name: "srv_t"}}
	p, _ := Resolve(config.Config{}, Plan)
	req, err := BuildRequest(RequestInput{Agent: p, Model: "a/b", Instructions: []InstructionFile{{Path: "/x/AGENTS.md", Content: "I"}}, History: hist, Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.System) != 3 || req.System[0] != p.Prompt || !strings.HasPrefix(req.System[1], "Tool notes:") {
		t.Fatalf("system: %q", req.System)
	}
	roles := []provider.Role{}
	for _, m := range req.Messages {
		roles = append(roles, m.Role)
	}
	want := []provider.Role{"user", "user", "assistant", "tool_result", "user"}
	if !reflect.DeepEqual(roles, want) || req.Messages[4].Text != "now" {
		t.Fatalf("messages: %+v", req.Messages)
	}
	if len(req.Tools) != 2 || req.Tools[0].Name != "read" || req.Tools[1].Name != "srv_t" {
		t.Fatalf("tools: %+v", req.Tools)
	}
}

func TestSubagentToolToggleAlias(t *testing.T) {
	off := Agent{Tools: map[string]bool{"task": false}}
	if off.ToolEnabled("subagent") {
		t.Fatal("task: false must turn subagent off")
	}
	on := Agent{Tools: map[string]bool{"task": false, "subagent": true}}
	if !on.ToolEnabled("subagent") {
		t.Fatal("a subagent flag wins over task")
	}
	cfg := config.Config{Agents: map[string]config.Agent{Build: {Permissions: config.Permissions{"task": {Action: config.ActionDeny}}}}}
	b, _ := Resolve(cfg, Build)
	if b.ToolEnabled("subagent") {
		t.Fatal("a task deny rule must hide subagent")
	}
}
