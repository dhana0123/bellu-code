package permission

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

func act(a string) config.PermissionRule { return config.PermissionRule{Action: a} }

func pats(p ...string) config.PermissionRule {
	r := config.PermissionRule{Patterns: []config.PatternRule{}}
	for i := 0; i+1 < len(p); i += 2 {
		r.Patterns = append(r.Patterns, config.PatternRule{Pattern: p[i], Action: p[i+1]})
	}
	return r
}

func TestDeniesAll(t *testing.T) {
	deny, allow, ask := config.ActionDeny, config.ActionAllow, config.ActionAsk
	cases := []struct {
		name          string
		global, agent config.Permissions
		tool          string
		want          bool
	}{
		{"no rules", nil, nil, "read", false},
		{"tool deny", nil, config.Permissions{"write": act(deny)}, "write", true},
		{"wildcard deny", nil, config.Permissions{"*": act(deny)}, "srv_x", true},
		{"wildcard deny, tool allow", nil, config.Permissions{"*": act(deny), "read": act(allow)}, "read", false},
		{"catch-all pattern deny", nil, config.Permissions{"shell": pats("*", deny)}, "shell", true},
		{"later pattern opens", nil, config.Permissions{"shell": pats("*", deny, "git *", ask)}, "shell", false},
		{"earlier pattern is shadowed", nil, config.Permissions{"shell": pats("git *", allow, "*", deny)}, "shell", true},
		{"partial deny falls to wildcard deny", nil, config.Permissions{"shell": pats("rm *", deny), "*": act(deny)}, "shell", true},
		{"partial deny, no wildcard", nil, config.Permissions{"shell": pats("rm *", deny)}, "shell", false},
		{"global decides the rest", config.Permissions{"*": act(deny)}, config.Permissions{"shell": pats("rm *", deny)}, "shell", true},
		{"agent allow beats global deny", config.Permissions{"read": act(deny)}, config.Permissions{"read": act(allow)}, "read", false},
		{"global deny only", config.Permissions{"edit": act(deny)}, nil, "edit", true},
	}
	for _, c := range cases {
		if got := DeniesAll(c.global, c.agent, c.tool); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestOutsideAllowed(t *testing.T) {
	agent := config.Permissions{"*": act(config.ActionAllow), ExternalDirectory: act(config.ActionAllow)}
	if !OutsideAllowed(nil, agent, "/etc/hosts") {
		t.Fatal("explicit rule ignored")
	}
	// The "*" rule alone never opens outside paths.
	if OutsideAllowed(config.Permissions{"*": act(config.ActionAllow)}, nil, "/etc/hosts") {
		t.Fatal("wildcard opened outside paths")
	}

	m := New(nil, config.Permissions{"read": act(config.ActionAllow)})
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // an ask with an ended context is a rejection
	c := Check{SessionID: "s", Tool: "read", Target: "/etc/hosts", Outside: true}
	if got := m.Check(ctx, c); got != Rejected {
		t.Fatalf("outside without rule: %v", got)
	}
	c.Agent = config.Permissions{ExternalDirectory: act(config.ActionAllow)}
	if got := m.Check(ctx, c); got != Allowed {
		t.Fatalf("outside with rule: %v", got)
	}
}

func TestSubagentUsesTaskRules(t *testing.T) {
	old := config.Permissions{"task": pats("*", config.ActionAllow, "secret", config.ActionDeny)}
	if a := Evaluate(nil, old, "subagent", "general"); a != config.ActionAllow {
		t.Fatalf("task rule not applied: %s", a)
	}
	if a := Evaluate(old, nil, "subagent", "secret"); a != config.ActionDeny {
		t.Fatalf("global task rule not applied: %s", a)
	}
	// A rule under subagent wins over the one under task.
	both := config.Permissions{"task": act(config.ActionDeny), "subagent": act(config.ActionAllow)}
	if a := Evaluate(nil, both, "subagent", "general"); a != config.ActionAllow {
		t.Fatalf("subagent rule must win: %s", a)
	}
	if !DeniesAll(nil, config.Permissions{"task": act(config.ActionDeny)}, "subagent") {
		t.Fatal("task deny must hide subagent")
	}
	if DeniesAll(nil, both, "subagent") {
		t.Fatal("subagent allow must keep the tool")
	}
	// Saved approvals stored under task still allow subagent calls.
	rules := []Rule{{Tool: "task", Pattern: "explore"}}
	if !savedAllows(rules, Check{Tool: "subagent", Target: "explore"}) || savedAllows(rules, Check{Tool: "subagent", Target: "general"}) {
		t.Fatal("saved task rule")
	}
}
