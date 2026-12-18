package permission

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
)

var (
	propTools   = []string{"read", "write", "shell"}
	propTargets = []string{"a", "a/b", "c.txt", "src/x"}
	propPats    = []string{"*", "a*", "src/*", "c.txt", "a/b"}
	propActions = []string{config.ActionAllow, config.ActionAsk, config.ActionDeny}
)

func genRule(t *rapid.T, label string) config.PermissionRule {
	if rapid.Bool().Draw(t, label+"-single") {
		return config.PermissionRule{Action: rapid.SampledFrom(propActions).Draw(t, label+"-action")}
	}
	n := rapid.IntRange(1, 3).Draw(t, label+"-n")
	var ps []config.PatternRule
	for i := 0; i < n; i++ {
		ps = append(ps, config.PatternRule{
			Pattern: rapid.SampledFrom(propPats).Draw(t, label+"-pat"),
			Action:  rapid.SampledFrom(propActions).Draw(t, label+"-pact"),
		})
	}
	return config.PermissionRule{Patterns: ps}
}

func genPerms(t *rapid.T, label string) config.Permissions {
	p := config.Permissions{}
	for _, k := range append([]string{"*"}, propTools...) {
		if rapid.Bool().Draw(t, label+"-has-"+k) {
			p[k] = genRule(t, label+"-"+k)
		}
	}
	return p
}

// Independent model of rule matching: literal, "*" and trailing-"*" prefix
// patterns only.
func modelMatch(pat, s string) bool {
	if strings.HasSuffix(pat, "*") {
		return strings.HasPrefix(s, strings.TrimSuffix(pat, "*"))
	}
	return pat == s
}

func modelLayer(p config.Permissions, tool, target string) (string, bool) {
	for _, k := range []string{tool, "*"} {
		r, ok := p[k]
		if !ok {
			continue
		}
		if r.Patterns == nil {
			return r.Action, true
		}
		for i := len(r.Patterns) - 1; i >= 0; i-- {
			if modelMatch(r.Patterns[i].Pattern, target) {
				return r.Patterns[i].Action, true
			}
		}
	}
	return "", false
}

func modelAction(global, agent config.Permissions, tool, target string) string {
	if a, ok := modelLayer(agent, tool, target); ok {
		return a
	}
	if a, ok := modelLayer(global, tool, target); ok {
		return a
	}
	return config.ActionAsk
}

func requestedEvents(t *rapid.T, bus *event.Bus) []Request {
	var out []Request
	for _, ev := range bus.Snapshot() {
		if ev.Type != EventRequested {
			continue
		}
		var r Request
		if err := json.Unmarshal(ev.Data, &r); err != nil {
			t.Fatalf("bad event payload: %v", err)
		}
		out = append(out, r)
	}
	return out
}

// askAndReply runs Check, waits for its pending request, answers it and
// returns the decision and the request.
func askAndReply(t *rapid.T, m *Manager, c Check, reply string) (Decision, Request) {
	done := make(chan Decision, 1)
	go func() { done <- m.Check(context.Background(), c) }()
	deadline := time.Now().Add(5 * time.Second)
	var reqs []Request
	for time.Now().Before(deadline) {
		if reqs = m.List(c.SessionID); len(reqs) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(reqs) != 1 {
		t.Fatalf("want 1 pending request, got %d", len(reqs))
	}
	select {
	case d := <-done:
		t.Fatalf("Check returned %v before a reply", d)
	default:
	}
	if err := m.Reply(reqs[0].ID, reply); err != nil {
		t.Fatalf("reply: %v", err)
	}
	return <-done, reqs[0]
}

// Feature: bellu-code-clean-rebuild, Property 22: Permission decisions
//
// **Validates: Requirements 10.2, 10.3, 10.4, 10.6**
func TestPropertyPermissionDecisions(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		global := genPerms(t, "global")
		agent := genPerms(t, "agent")
		tool := rapid.SampledFrom(propTools).Draw(t, "tool")
		target := rapid.SampledFrom(propTargets).Draw(t, "target")
		project := "prj_1"

		bus := event.New()
		m := New(bus, nil)

		// Build the remembered set with everything-asks rules, then install
		// the rules under test. Remembered approvals survive SetGlobal.
		type memo struct{ tool, target string }
		var mem []memo
		for i, n := 0, rapid.IntRange(0, 2).Draw(t, "nmem"); i < n; i++ {
			mt := memo{rapid.SampledFrom(propTools).Draw(t, "mtool"), rapid.SampledFrom(propTargets).Draw(t, "mtarget")}
			// allow-always saves "*" for the tool, so a second approval of
			// the same tool is already allowed and asks nothing.
			dup := false
			for _, e := range mem {
				dup = dup || e.tool == mt.tool
			}
			if dup {
				continue
			}
			d, _ := askAndReply(t, m, Check{SessionID: "ses_m", ProjectID: project, Tool: mt.tool, Target: mt.target}, ReplyAllowAlways)
			if d != Allowed {
				t.Fatalf("allow-always gave %v", d)
			}
			mem = append(mem, mt)
		}
		m.SetGlobal(global)
		before := len(requestedEvents(t, bus))

		check := Check{SessionID: "ses_1", ProjectID: project, Tool: tool, Target: target, Agent: agent}
		action := modelAction(global, agent, tool, target)
		remembered := false
		for _, mt := range mem {
			if mt.tool == tool {
				remembered = true
			}
		}

		switch {
		case action == config.ActionDeny:
			if d := m.Check(context.Background(), check); d != Denied {
				t.Fatalf("deny rule: got %v", d)
			}
			if got := len(requestedEvents(t, bus)); got != before {
				t.Fatalf("deny published %d events", got-before)
			}
		case action == config.ActionAllow || remembered:
			if d := m.Check(context.Background(), check); d != Allowed {
				t.Fatalf("allow/remembered: got %v", d)
			}
			if got := len(requestedEvents(t, bus)); got != before {
				t.Fatalf("allow published %d events", got-before)
			}
		default:
			d, req := askAndReply(t, m, check, ReplyAllowOnce)
			if d != Allowed {
				t.Fatalf("allow-once: got %v", d)
			}
			evs := requestedEvents(t, bus)
			if len(evs) != before+1 {
				t.Fatalf("ask published %d events", len(evs)-before)
			}
			last := evs[len(evs)-1]
			if !reflect.DeepEqual(last, req) || last.ID == "" || last.SessionID != "ses_1" || last.Tool != tool || last.Target != target {
				t.Fatalf("event payload %+v does not match call", last)
			}
		}
	})
}

// Feature: bellu-code-clean-rebuild, Property 22: Permission decisions
// (allow-always memory)
//
// **Validates: Requirements 10.2, 10.3, 10.4, 10.6**
func TestPropertyAllowAlwaysMemory(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		global := genPerms(t, "global")
		tool := rapid.SampledFrom(propTools).Draw(t, "tool")
		target := rapid.SampledFrom(propTargets).Draw(t, "target")

		bus := event.New()
		m := New(bus, nil)
		if d, _ := askAndReply(t, m, Check{SessionID: "s", ProjectID: "p1", Tool: tool, Target: target}, ReplyAllowAlways); d != Allowed {
			t.Fatalf("allow-always gave %v", d)
		}
		m.SetGlobal(global)
		before := len(requestedEvents(t, bus))

		// Same tool, same target, same project: runs unless denied, no event.
		want := Allowed
		if modelAction(global, nil, tool, target) == config.ActionDeny {
			want = Denied
		}
		if d := m.Check(context.Background(), Check{SessionID: "s2", ProjectID: "p1", Tool: tool, Target: target}); d != want {
			t.Fatalf("remembered target: got %v want %v", d, want)
		}
		if got := len(requestedEvents(t, bus)); got != before {
			t.Fatalf("remembered target published %d events", got-before)
		}

		// The approval saved "*" for the tool, so another target of the
		// same project runs too, without an event.
		other := rapid.SampledFrom(propTargets).Draw(t, "other")
		want = Allowed
		if modelAction(global, nil, tool, other) == config.ActionDeny {
			want = Denied
		}
		if d := m.Check(context.Background(), Check{SessionID: "s2", ProjectID: "p1", Tool: tool, Target: other}); d != want {
			t.Fatalf("saved tool approval: got %v want %v", d, want)
		}

		// Another project still follows the rules.
		for _, c := range []Check{
			{SessionID: "s3", ProjectID: "p2", Tool: tool, Target: target},
		} {
			action := modelAction(global, nil, tool, c.Target)
			switch action {
			case config.ActionDeny:
				if d := m.Check(context.Background(), c); d != Denied {
					t.Fatalf("got %v want Denied for %+v", d, c)
				}
			case config.ActionAllow:
				if d := m.Check(context.Background(), c); d != Allowed {
					t.Fatalf("got %v want Allowed for %+v", d, c)
				}
			default:
				n := len(requestedEvents(t, bus))
				if d, _ := askAndReply(t, m, c, ReplyReject); d != Rejected {
					t.Fatalf("got %v want Rejected for %+v", d, c)
				}
				if got := len(requestedEvents(t, bus)); got != n+1 {
					t.Fatalf("ask published %d events for %+v", got-n, c)
				}
			}
		}
	})
}
