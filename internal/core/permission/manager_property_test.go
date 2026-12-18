package permission_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/permission"
)

var askAll = config.Permissions{"*": {Action: config.ActionAsk}}

// waitPending starts c and waits until it is pending.
func waitPending(t *rapid.T, m *permission.Manager, c permission.Check) (chan permission.Verdict, permission.Request) {
	before := len(m.List(""))
	ch := make(chan permission.Verdict, 1)
	go func() { ch <- m.CheckVerdict(context.Background(), c) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(m.List("")) == before {
		if time.Now().After(deadline) {
			t.Fatal("no pending request")
		}
		time.Sleep(time.Millisecond)
	}
	all := m.List("")
	return ch, all[len(all)-1]
}

func requested(bus *event.Bus) int {
	n := 0
	for _, e := range bus.Snapshot() {
		if e.Type == permission.EventRequested {
			n++
		}
	}
	return n
}

// asks reports whether c would ask: it waits briefly and counts the event.
func asks(m *permission.Manager, bus *event.Bus, c permission.Check) bool {
	before := requested(bus)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	d := m.Check(ctx, c)
	return d == permission.Rejected && requested(bus) > before
}

// Feature: bellu-agent-parity, Property 8: Saved approvals survive a restart
//
// **Validates: Requirements 4.1, 4.2, 4.3, 4.4, 4.7**
func TestParityProperty8SavedApprovalsSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	runs := 0
	rapid.Check(t, func(rt *rapid.T) {
		runs++
		path := filepath.Join(dir, fmt.Sprintf("b%d.db", runs))
		tools := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"write", "edit", "patch", "webfetch"}), 1, 4, rapid.ID[string]).Draw(rt, "tools")
		first := permission.New(nil, askAll)
		first.SetRuleStore(permission.FromStore(openStore(t, path)))
		for _, tool := range tools {
			ch, req := waitPending(rt, first, permission.Check{SessionID: "s", ProjectID: "prj_1", Tool: tool, Target: "f.go"})
			if err := first.Reply(req.ID, permission.ReplyAllowAlways); err != nil {
				rt.Fatal(err)
			}
			<-ch
		}
		// An allow-always reply without save patterns stores nothing.
		ch, req := waitPending(rt, first, permission.Check{SessionID: "s", ProjectID: "prj_1", Tool: "read", Outside: true})
		_ = first.Reply(req.ID, permission.ReplyAllowAlways)
		<-ch

		bus := event.New()
		second := permission.New(bus, askAll)
		second.SetRuleStore(permission.FromStore(openStore(t, path)))
		for _, tool := range tools {
			c := permission.Check{SessionID: "s2", ProjectID: "prj_1", Tool: tool, Target: rapid.StringMatching(`[a-z]{1,6}\.go`).Draw(rt, "target")}
			if d := second.Check(context.Background(), c); d != permission.Allowed {
				rt.Fatalf("%s after restart = %v", tool, d)
			}
		}
		if requested(bus) != 0 {
			rt.Fatal("a saved approval published permission.requested")
		}
		rules, err := second.Rules("prj_1")
		if err != nil || len(rules) != len(tools) {
			rt.Fatalf("rules = %+v %v", rules, err)
		}
		victim := rules[rapid.IntRange(0, len(rules)-1).Draw(rt, "revoke")]
		if err := second.Revoke(victim.ID); err != nil {
			rt.Fatal(err)
		}
		if !asks(second, bus, permission.Check{SessionID: "s2", ProjectID: "prj_1", Tool: victim.Tool, Target: "x.go"}) {
			rt.Fatalf("revoked %s still allowed", victim.Tool)
		}
	})
}

type pend struct {
	ch    chan permission.Verdict
	req   permission.Request
	check permission.Check
}

// Feature: bellu-agent-parity, Property 9: Reject cascades within one session only
//
// **Validates: Requirements 5.1**
func TestParityProperty9RejectCascadesWithinSession(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		m := permission.New(nil, askAll)
		var ps []pend
		for i, s := range rapid.SliceOfN(rapid.SampledFrom([]string{"s1", "s2", "s3"}), 1, 8).Draw(rt, "sessions") {
			c := permission.Check{SessionID: s, ProjectID: "p", Tool: "write", Target: fmt.Sprintf("f%d", i)}
			ch, req := waitPending(rt, m, c)
			ps = append(ps, pend{ch, req, c})
		}
		r := ps[rapid.IntRange(0, len(ps)-1).Draw(rt, "rejected")]
		fb := rapid.StringMatching(`[a-z ]{0,20}`).Draw(rt, "feedback")
		if err := m.ReplyWith(r.req.ID, permission.ReplyInput{Value: permission.ReplyReject, Feedback: fb}); err != nil {
			rt.Fatal(err)
		}
		left := map[string]bool{}
		for _, q := range m.List("") {
			left[q.ID] = true
		}
		for _, p := range ps {
			if p.check.SessionID == r.check.SessionID {
				if v := <-p.ch; v.Decision != permission.Rejected || v.Feedback != fb {
					rt.Fatalf("%s: %+v", p.req.ID, v)
				}
				if left[p.req.ID] {
					rt.Fatalf("%s still pending", p.req.ID)
				}
			} else if !left[p.req.ID] {
				rt.Fatalf("request of %s answered", p.check.SessionID)
			}
		}
		for _, q := range m.List("") {
			_ = m.Reply(q.ID, permission.ReplyAllowOnce)
		}
	})
}

// Feature: bellu-agent-parity, Property 10: Always-approval cascades exactly to matching requests
//
// **Validates: Requirements 5.2**
func TestParityProperty10AllowAlwaysCascadesExactly(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		m := permission.New(nil, askAll)
		var ps []pend
		n := rapid.IntRange(1, 8).Draw(rt, "requests")
		for i := 0; i < n; i++ {
			c := permission.Check{
				SessionID: rapid.SampledFrom([]string{"s1", "s2"}).Draw(rt, "session"),
				ProjectID: rapid.SampledFrom([]string{"p", "q"}).Draw(rt, "project"),
				Tool:      rapid.SampledFrom([]string{"write", "edit"}).Draw(rt, "tool"),
				Target:    fmt.Sprintf("f%d", i),
			}
			ch, req := waitPending(rt, m, c)
			ps = append(ps, pend{ch, req, c})
		}
		r := ps[rapid.IntRange(0, len(ps)-1).Draw(rt, "approved")]
		if err := m.Reply(r.req.ID, permission.ReplyAllowAlways); err != nil {
			rt.Fatal(err)
		}
		left := map[string]bool{}
		for _, q := range m.List("") {
			left[q.ID] = true
		}
		for _, p := range ps {
			match := p.check.ProjectID == r.check.ProjectID && p.check.Tool == r.check.Tool
			if match {
				if v := <-p.ch; v.Decision != permission.Allowed {
					rt.Fatalf("%s: %+v", p.req.ID, v)
				}
				if left[p.req.ID] {
					rt.Fatalf("matching %s still pending", p.req.ID)
				}
			} else if !left[p.req.ID] {
				rt.Fatalf("non-matching %s (%s/%s) answered", p.req.ID, p.check.ProjectID, p.check.Tool)
			}
		}
		for _, q := range m.List("") {
			_ = m.Reply(q.ID, permission.ReplyAllowOnce)
		}
	})
}
