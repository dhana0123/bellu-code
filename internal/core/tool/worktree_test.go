package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/worktree"
)

type fakeHost struct {
	calls []string
	err   error
}

func (f *fakeHost) Create(_ context.Context, sid, branch string) (worktree.Worktree, error) {
	f.calls = append(f.calls, "create "+sid+" "+branch)
	return worktree.Worktree{Directory: "/wt/" + branch, Branch: branch}, f.err
}
func (f *fakeHost) Leave(_ context.Context, sid string, force bool) (string, error) {
	f.calls = append(f.calls, "leave "+sid)
	if force {
		f.calls[len(f.calls)-1] += " force"
	}
	return "/wt/x", f.err
}
func (f *fakeHost) Switch(_ context.Context, sid, dir string) error {
	f.calls = append(f.calls, "switch "+sid+" "+dir)
	return f.err
}

func TestWorktreeTool(t *testing.T) {
	h := &fakeHost{}
	w := NewWorktree(h)
	call := func(args map[string]any) Result {
		raw, _ := json.Marshal(args)
		res, err := Invoke(context.Background(), w, Call{ID: "c", SessionID: "s1", Input: raw})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if r := call(map[string]any{"action": "create", "branch": "fix"}); r.IsError || !strings.Contains(r.Text, "/wt/fix") {
		t.Fatalf("create: %+v", r)
	}
	if r := call(map[string]any{"action": "switch"}); r.IsError || !strings.Contains(r.Text, "project folder") {
		t.Fatalf("switch back: %+v", r)
	}
	if r := call(map[string]any{"action": "remove", "force": true}); r.IsError {
		t.Fatalf("remove: %+v", r)
	}
	if r := call(map[string]any{"action": "create"}); !r.IsError {
		t.Fatal("create without branch accepted")
	}
	want := "create s1 fix|switch s1 |leave s1 force"
	if got := strings.Join(h.calls, "|"); got != want {
		t.Fatalf("calls = %q, want %q", got, want)
	}
	h.err = errors.New("dirty")
	if r := call(map[string]any{"action": "remove"}); !r.IsError || !strings.Contains(r.Text, "dirty") {
		t.Fatalf("error: %+v", r)
	}
	tg, _ := w.Target(json.RawMessage(`{"action":"create","branch":"x"}`))
	if tg.Kind != TargetName || tg.Value != "create" || PermissionKey(w) != "worktree" {
		t.Fatalf("target = %+v key = %s", tg, PermissionKey(w))
	}
	if NewWorktree(nil).Offered() || !w.Offered() {
		t.Fatal("offered")
	}
}
