package permission_test

import (
	"context"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
)

func decided(t *testing.T, ch chan permission.Verdict) permission.Verdict {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("request was not answered")
		return permission.Verdict{}
	}
}

// "Allow all in project" approves the request and every pending one of the
// project, then later calls of any tool there run without asking. Other
// projects, outside paths and deny rules are not affected.
func TestAllowProjectReply(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		m := permission.New(nil, config.Permissions{"*": {Action: config.ActionAsk}, "webfetch": {Action: config.ActionDeny}})
		shell, shellReq := waitPending(rt, m, permission.Check{SessionID: "s1", ProjectID: "p", Tool: "shell", Target: "cd /x && go build ./...", Command: true})
		edit, _ := waitPending(rt, m, permission.Check{SessionID: "s2", ProjectID: "p", Tool: "edit", Target: "a.go"})
		other, otherReq := waitPending(rt, m, permission.Check{SessionID: "s3", ProjectID: "q", Tool: "edit", Target: "b.go"})
		if err := m.ReplyWith(shellReq.ID, permission.ReplyInput{Value: permission.ReplyAllowProject}); err != nil {
			rt.Fatal(err)
		}
		for _, ch := range []chan permission.Verdict{shell, edit} {
			select {
			case v := <-ch:
				if v.Decision != permission.Allowed {
					rt.Fatalf("pending request of the project: %+v", v)
				}
			case <-time.After(5 * time.Second):
				rt.Fatal("pending request of the project was not released")
			}
		}
		if left := m.List(""); len(left) != 1 || left[0].ID != otherReq.ID {
			rt.Fatalf("pending after allow-project: %+v", left)
		}
		ctx := context.Background()
		tool := rapid.SampledFrom([]string{"shell", "edit", "write", "read", "task"}).Draw(rt, "tool")
		target := rapid.StringMatching(`[a-z./ ]{1,20}`).Draw(rt, "target")
		if d := m.Check(ctx, permission.Check{ProjectID: "p", Tool: tool, Target: target, Command: tool == "shell"}); d != permission.Allowed {
			rt.Fatalf("%s %q in the project: %v", tool, target, d)
		}
		if d := m.Check(ctx, permission.Check{ProjectID: "p", Tool: "webfetch", Target: "https://x"}); d != permission.Denied {
			rt.Fatalf("deny rule: %v", d)
		}
		if d := m.Check(ctx, permission.Check{ProjectID: "p", Tool: "edit", Target: "/etc/hosts", Outside: true, NoAsk: true}); d == permission.Allowed {
			rt.Fatal("an outside path was approved by the project-wide rule")
		}
		_ = m.Reply(otherReq.ID, permission.ReplyAllowOnce)
		<-other
	})
}

// AllowProject (the settings switch) saves one rule, releases pending requests
// of the project, and revoking the rule makes calls ask again.
func TestAllowProjectSwitch(t *testing.T) {
	m := permission.New(nil, config.Permissions{"*": {Action: config.ActionAsk}})
	ch := make(chan permission.Verdict, 1)
	go func() {
		ch <- m.CheckVerdict(context.Background(), permission.Check{SessionID: "s", ProjectID: "p", Tool: "write", Target: "x"})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(m.List("")) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no pending request")
		}
		time.Sleep(time.Millisecond)
	}
	rule, err := m.AllowProject("p")
	if err != nil {
		t.Fatal(err)
	}
	if v := decided(t, ch); v.Decision != permission.Allowed {
		t.Fatalf("pending: %+v", v)
	}
	again, err := m.AllowProject("p")
	if err != nil || again.ID != rule.ID {
		t.Fatalf("second AllowProject: %+v %v", again, err)
	}
	if rs, _ := m.Rules("p"); len(rs) != 1 || rs[0].Tool != permission.AnyTool || rs[0].Pattern != "*" {
		t.Fatalf("rules %+v", rs)
	}
	if err := m.Revoke(rule.ID); err != nil {
		t.Fatal(err)
	}
	if d := m.Check(context.Background(), permission.Check{ProjectID: "p", Tool: "write", Target: "x", NoAsk: true}); d == permission.Allowed {
		t.Fatal("still allowed after revoke")
	}
	if _, err := m.AllowProject(""); err == nil {
		t.Fatal("empty project accepted")
	}
}
