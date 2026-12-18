package permission_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func openStore(t *testing.T, path string) *session.Store {
	t.Helper()
	db, err := session.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, _ = db.Exec(`INSERT OR IGNORE INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`)
	return session.NewStore(db, nil)
}

func TestSavedApprovalSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bellu.db")
	ask := config.Permissions{"*": {Action: config.ActionAsk}}

	first := permission.New(nil, ask)
	first.SetRuleStore(permission.FromStore(openStore(t, path)))
	done := make(chan permission.Decision, 1)
	go func() {
		done <- first.Check(ctx, permission.Check{SessionID: "s", ProjectID: "prj_1", Tool: "write", Target: "a.go"})
	}()
	for len(first.List("s")) == 0 {
	}
	if err := first.Reply(first.List("s")[0].ID, permission.ReplyAllowAlways); err != nil {
		t.Fatal(err)
	}
	if d := <-done; d != permission.Allowed {
		t.Fatalf("decision = %v", d)
	}

	// A new manager over the reopened database allows the call without asking.
	second := permission.New(nil, ask)
	second.SetRuleStore(permission.FromStore(openStore(t, path)))
	if d := second.Check(ctx, permission.Check{SessionID: "s2", ProjectID: "prj_1", Tool: "write", Target: "b.go"}); d != permission.Allowed {
		t.Fatalf("after restart = %v", d)
	}
	rules, err := second.Rules("prj_1")
	if err != nil || len(rules) != 1 || rules[0].Pattern != "*" {
		t.Fatalf("rules = %+v %v", rules, err)
	}
}
