package agent_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
)

// writeTools has one tool, "write", that sets file a.txt of root.
type writeTools struct{ root string }

func (writeTools) Specs() []provider.ToolSpec { return []provider.ToolSpec{{Name: "write"}} }
func (w writeTools) Run(_ context.Context, c provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	return agent.ToolOutput{Text: "ok"}, os.WriteFile(filepath.Join(w.root, "a.txt"), []byte("changed\n"), 0o644)
}

func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("orig\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestStepRecordsChangesAndRevertRestoresThem(t *testing.T) {
	ctx := context.Background()
	root := gitRepo(t)
	snaps, err := snapshot.Open(ctx, snapshot.Options{DataDir: filepath.Join(t.TempDir(), "snap"), Root: root, Enabled: true})
	if err != nil || snaps.Mode() != snapshot.ModeGit {
		t.Fatalf("snapshots: %v %v", snaps.Mode(), err)
	}
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: "c1", Name: "write", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}}, fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}})
	_, st, bus, sid := setup(t, p)
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: sid, Provider: p, Tools: writeTools{root}, Snapshots: snaps})
	info, err := r.Start(ctx, agent.PromptInput{Text: "edit", Agent: agent.Agent{Name: "build"}, Model: "fake/m"})
	if err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := r.Wait(wctx); err != nil {
		t.Fatal(err)
	}

	msgs, _ := st.Messages(ctx, sid)
	step := msgs[1].Message
	if step.SnapshotStart == "" || step.SnapshotEnd == "" || !reflect.DeepEqual(step.ChangedFiles, []string{"a.txt"}) {
		t.Fatalf("step = %+v", step)
	}
	if msgs[2].Message.ChangedFiles != nil {
		t.Fatalf("the text step changed nothing: %+v", msgs[2].Message.ChangedFiles)
	}
	a := filepath.Join(root, "a.txt")
	if readFile(t, a) != "changed\n" {
		t.Fatal("tool did not write")
	}

	rv := &agent.Reverter{Store: st, Snap: snaps}
	sess, err := rv.Revert(ctx, sid, info.MessageID, true)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, a) != "orig\n" {
		t.Fatalf("after revert a.txt = %q", readFile(t, a))
	}
	if sess.Revert == nil || !sess.Revert.Tracked || len(sess.Revert.Files) != 1 || sess.Revert.Files[0].Path != "a.txt" {
		t.Fatalf("revert = %+v", sess.Revert)
	}
	if vis := session.Visible(msgs, sess.Revert); len(vis) != 0 {
		t.Fatalf("visible after revert = %d", len(vis))
	}

	if _, err := rv.Unrevert(ctx, sid); err != nil {
		t.Fatal(err)
	}
	if readFile(t, a) != "changed\n" {
		t.Fatalf("after unrevert a.txt = %q", readFile(t, a))
	}

	// Revert again and commit: exactly the hidden messages are deleted.
	if _, err := rv.Revert(ctx, sid, info.MessageID, true); err != nil {
		t.Fatal(err)
	}
	if err := rv.Commit(ctx, sid); err != nil {
		t.Fatal(err)
	}
	left, _ := st.Messages(ctx, sid)
	if len(left) != 0 {
		t.Fatalf("messages after commit = %d", len(left))
	}
	if s, _ := st.GetSession(ctx, sid); s.Revert != nil {
		t.Fatalf("revert not cleared: %+v", s.Revert)
	}
	if readFile(t, a) != "orig\n" {
		t.Fatalf("after commit a.txt = %q", readFile(t, a))
	}
}

func TestRevertWithoutFilesOnlyHidesMessages(t *testing.T) {
	ctx := context.Background()
	p := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "hi"}}})
	r, st, _, sid := setup(t, p)
	info, err := r.Start(ctx, agent.PromptInput{Text: "x", Agent: agent.Agent{Name: "build"}, Model: "fake/m"})
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Wait(ctx)
	rv := &agent.Reverter{Store: st} // no snapshot store
	sess, err := rv.Revert(ctx, sid, info.MessageID, true)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Revert == nil || sess.Revert.Tracked {
		t.Fatalf("revert = %+v", sess.Revert)
	}
}
