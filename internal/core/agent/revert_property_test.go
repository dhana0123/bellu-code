package agent_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
)

var revertFiles = []string{"a.txt", "b.txt", "c.txt"}

// putTools writes {"path", "content"} under root.
type putTools struct{ root string }

func (putTools) Specs() []provider.ToolSpec { return []provider.ToolSpec{{Name: "write"}} }
func (p putTools) Run(_ context.Context, c provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	var in struct{ Path, Content string }
	_ = json.Unmarshal(c.Arguments, &in)
	return agent.ToolOutput{Text: "ok"}, os.WriteFile(filepath.Join(p.root, in.Path), []byte(in.Content), 0o644)
}

// tree reads revertFiles; a missing file is "<missing>".
func tree(root string) map[string]string {
	out := map[string]string{}
	for _, f := range revertFiles {
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			out[f] = "<missing>"
		} else {
			out[f] = string(b)
		}
	}
	return out
}

func dirHash(t *rapid.T, dir string) string {
	h := sha256.New()
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		fmt.Fprintf(h, "%s\x00%x\x00", strings.TrimPrefix(p, dir), sha256.Sum256(b))
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))
}

type revertRig struct {
	root   string
	st     *session.Store
	sid    string
	snaps  *snapshot.Store
	rv     *agent.Reverter
	before []map[string]string // work tree before turn i
	users  []string            // user message id of turn i
	writes [][]string          // files written in turn i
	git    string              // hash of the user's .git before any snapshot
}

// buildHistory runs 1..3 turns that each write some files.
func buildHistory(tt *testing.T, t *rapid.T) *revertRig {
	ctx := context.Background()
	root := gitRepo(tt)
	gitHash := dirHash(t, filepath.Join(root, ".git"))
	snaps, err := snapshot.Open(ctx, snapshot.Options{DataDir: filepath.Join(tt.TempDir(), "snap"), Root: root, Enabled: true})
	if err != nil || snaps.Mode() != snapshot.ModeGit {
		t.Fatalf("snapshots: %v", err)
	}
	turns := rapid.IntRange(1, 3).Draw(t, "turns")
	var script []fake.Turn
	var writes [][]string
	for i := 0; i < turns; i++ {
		files := rapid.SliceOfNDistinct(rapid.SampledFrom(revertFiles), 1, 2, rapid.ID[string]).Draw(t, "files")
		var parts []provider.Part
		for j, f := range files {
			args, _ := json.Marshal(map[string]string{"path": f, "content": fmt.Sprintf("t%d-%s\n", i, rapid.StringMatching(`[a-z]{0,6}`).Draw(t, "text"))})
			parts = append(parts, provider.ToolCall{ID: fmt.Sprintf("c%d_%d", i, j), Name: "write", Arguments: args})
		}
		parts = append(parts, provider.Finish{Reason: provider.FinishToolCalls})
		script = append(script, fake.Turn{Parts: parts}, say("ok"))
		writes = append(writes, files)
	}
	p := fake.New(script...)
	_, st, bus, sid := setup(tt, p)
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: sid, Provider: p, Tools: putTools{root}, Snapshots: snaps})
	rig := &revertRig{root: root, st: st, sid: sid, snaps: snaps, rv: &agent.Reverter{Store: st, Snap: snaps}, writes: writes, git: gitHash}
	for i := 0; i < turns; i++ {
		rig.before = append(rig.before, tree(root))
		info, err := r.Start(ctx, agent.PromptInput{Text: fmt.Sprintf("turn %d", i), Agent: agent.Agent{Name: "build"}, Model: "fake/m"})
		if err != nil {
			t.Fatal(err)
		}
		wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err = r.Wait(wctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		rig.users = append(rig.users, info.MessageID)
	}
	return rig
}

// Feature: bellu-agent-parity, Property 16: The user's git data is never changed
// Feature: bellu-agent-parity, Property 17: Revert restores the start state of changed files only
// Feature: bellu-agent-parity, Property 18: Revert then unrevert is the identity
//
// **Validates: Requirements 11.3, 11.4, 12.1, 12.2, 12.3, 12.4**
func TestParityProperty16To18RevertRoundTrip(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		ctx := context.Background()
		rig := buildHistory(tt, t)
		gitBefore := rig.git
		now := tree(rig.root)
		k := rapid.IntRange(0, len(rig.users)-1).Draw(t, "boundary")
		files := rapid.Bool().Draw(t, "files")
		if _, err := rig.rv.Revert(ctx, rig.sid, rig.users[k], files); err != nil {
			t.Fatal(err)
		}
		got := tree(rig.root)
		if !files {
			if fmt.Sprint(got) != fmt.Sprint(now) {
				t.Fatalf("files:false changed the tree: %v -> %v", now, got)
			}
		} else if fmt.Sprint(got) != fmt.Sprint(rig.before[k]) {
			t.Fatalf("revert to turn %d: %v, want %v", k, got, rig.before[k])
		}
		if files && rapid.Bool().Draw(t, "reRevert") {
			k2 := rapid.IntRange(0, len(rig.users)-1).Draw(t, "boundary2")
			if _, err := rig.rv.Revert(ctx, rig.sid, rig.users[k2], true); err != nil {
				t.Fatal(err)
			}
			if got := tree(rig.root); fmt.Sprint(got) != fmt.Sprint(rig.before[k2]) {
				t.Fatalf("re-revert to turn %d: %v, want %v", k2, got, rig.before[k2])
			}
		}
		if _, err := rig.rv.Unrevert(ctx, rig.sid); err != nil {
			t.Fatal(err)
		}
		if got := tree(rig.root); fmt.Sprint(got) != fmt.Sprint(now) {
			t.Fatalf("unrevert: %v, want %v", got, now)
		}
		if err := rig.snaps.Pack(ctx); err != nil {
			t.Fatal(err)
		}
		if dirHash(t, filepath.Join(rig.root, ".git")) != gitBefore {
			t.Fatal("the user's .git changed")
		}
	})
}

// Feature: bellu-agent-parity, Property 19: Commit removes exactly the hidden messages
// Feature: bellu-agent-parity, Property 20: Diffs agree with recorded changes
//
// **Validates: Requirements 12.5, 12.6, 13.1, 13.2**
func TestParityProperty19And20CommitAndDiffs(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		ctx := context.Background()
		rig := buildHistory(tt, t)
		msgs, _ := rig.st.Messages(ctx, rig.sid)
		// Property 20: each step's diff lists exactly its changed files.
		for _, m := range msgs {
			msg := m.Message
			if msg.Role != session.RoleAssistant || msg.SnapshotStart == "" || msg.SnapshotEnd == "" {
				continue
			}
			changes, err := rig.snaps.Diff(ctx, snapshot.ID(msg.SnapshotStart), snapshot.ID(msg.SnapshotEnd), nil, true)
			if err != nil {
				t.Fatal(err)
			}
			var paths []string
			for _, fc := range changes {
				paths = append(paths, fc.Path)
				add, del := 0, 0
				for _, line := range strings.Split(fc.Patch, "\n") {
					switch {
					case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
					case strings.HasPrefix(line, "+"):
						add++
					case strings.HasPrefix(line, "-"):
						del++
					}
				}
				if add != fc.Additions || del != fc.Deletions {
					t.Fatalf("%s: +%d -%d, patch has +%d -%d", fc.Path, fc.Additions, fc.Deletions, add, del)
				}
			}
			slices.Sort(paths)
			want := slices.Clone(msg.ChangedFiles)
			slices.Sort(want)
			if !slices.Equal(paths, want) {
				t.Fatalf("diff paths %v, changed_files %v", paths, want)
			}
		}
		// Property 19: commit deletes exactly the messages from the boundary on.
		k := rapid.IntRange(0, len(rig.users)-1).Draw(t, "boundary")
		var cut int64 = -1
		for _, m := range msgs {
			if m.Message.ID == rig.users[k] {
				cut = m.Message.Seq
			}
		}
		if _, err := rig.rv.Revert(ctx, rig.sid, rig.users[k], rapid.Bool().Draw(t, "files")); err != nil {
			t.Fatal(err)
		}
		if err := rig.rv.Commit(ctx, rig.sid); err != nil {
			t.Fatal(err)
		}
		left, _ := rig.st.Messages(ctx, rig.sid)
		var want []string
		for _, m := range msgs {
			if m.Message.Seq < cut {
				want = append(want, m.Message.ID)
			}
		}
		var got []string
		for i, m := range left {
			got = append(got, m.Message.ID)
			if i < len(msgs) {
				a, _ := json.Marshal(msgs[i])
				b, _ := json.Marshal(m)
				if string(a) != string(b) {
					t.Fatalf("kept message %s changed", m.Message.ID)
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("after commit %v, want %v", got, want)
		}
		if s, _ := rig.st.GetSession(ctx, rig.sid); s.Revert != nil {
			t.Fatal("revert not cleared")
		}
	})
}
