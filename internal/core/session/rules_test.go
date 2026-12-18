package session_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func ruleStore(t *testing.T, path string) *session.Store {
	t.Helper()
	db, err := session.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, _ = db.Exec(`INSERT OR IGNORE INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`)
	return session.NewStore(db, nil)
}

func TestRulesAddListUpdateDelete(t *testing.T) {
	ctx := context.Background()
	st := ruleStore(t, filepath.Join(t.TempDir(), "bellu.db"))
	rs, err := st.AddRules(ctx, "prj_1", "shell", []string{"git status *", "go test *"})
	if err != nil || len(rs) != 2 {
		t.Fatalf("add = %+v %v", rs, err)
	}
	again, err := st.AddRules(ctx, "prj_1", "shell", []string{"git status *"})
	if err != nil || len(again) != 1 || again[0].ID != rs[0].ID {
		t.Fatalf("existing row must be kept: %+v %v", again, err)
	}
	all, err := st.ListRules(ctx, "prj_1")
	if err != nil || len(all) != 2 {
		t.Fatalf("list = %+v %v", all, err)
	}
	dup := "go test *"
	if _, err := st.UpdateRule(ctx, rs[0].ID, nil, &dup); !errors.Is(err, session.ErrConflict) {
		t.Fatalf("duplicate edit err = %v", err)
	}
	pat := "git *"
	if r, err := st.UpdateRule(ctx, rs[0].ID, nil, &pat); err != nil || r.Pattern != pat {
		t.Fatalf("edit = %+v %v", r, err)
	}
	if _, err := st.DeleteRule(ctx, rs[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteRule(ctx, rs[1].ID); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("second delete err = %v", err)
	}
	if left, _ := st.ListRules(ctx, ""); len(left) != 1 || left[0].Pattern != pat {
		t.Fatalf("left = %+v", left)
	}
}

func TestSettings(t *testing.T) {
	ctx := context.Background()
	st := ruleStore(t, filepath.Join(t.TempDir(), "bellu.db"))
	if _, ok, err := st.GetSetting(ctx, "k"); ok || err != nil {
		t.Fatalf("missing = %v %v", ok, err)
	}
	for _, v := range []string{`"a"`, `"b"`} {
		if err := st.SetSetting(ctx, "k", v); err != nil {
			t.Fatal(err)
		}
	}
	if v, ok, err := st.GetSetting(ctx, "k"); !ok || err != nil || v != `"b"` {
		t.Fatalf("get = %q %v %v", v, ok, err)
	}
}
