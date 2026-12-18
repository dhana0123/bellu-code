package permission

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/hook"
)

func TestPermissionEvaluateHookChangesEffect(t *testing.T) {
	h := &hook.Runner{Logger: func(string, ...any) {}}
	m := New(nil, config.Permissions{
		"read":  {Action: config.ActionAllow},
		"shell": {Action: config.ActionDeny},
		"*":     {Action: config.ActionAsk},
	})
	m.Hooks = h
	h.Register(hook.PermissionEvaluate, func(_ context.Context, ev *hook.Event) error {
		switch ev.Tool {
		case "read":
			*ev.Effect = hook.EffectDeny
		case "shell":
			*ev.Effect = hook.EffectAllow
		case "edit":
			*ev.Effect = "bogus" // ignored: the rules' effect (ask) stays
		}
		return nil
	})
	ctx := context.Background()
	if d := m.Check(ctx, Check{Tool: "read", Target: "a"}); d != Denied {
		t.Fatalf("read: %v", d)
	}
	if d := m.Check(ctx, Check{Tool: "shell", Target: "ls"}); d != Allowed {
		t.Fatalf("shell: %v", d)
	}
	ch, req := pendingCheck(t, m, Check{Tool: "edit", Target: "a"})
	if err := m.Reply(req.ID, ReplyAllowOnce); err != nil {
		t.Fatal(err)
	}
	if v := <-ch; v.Decision != Allowed {
		t.Fatalf("edit: %v", v.Decision)
	}
}
