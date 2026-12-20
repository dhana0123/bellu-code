package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Edits outside the session folder show in the changes list, built from the
// edit and write calls; files inside the folder and failed calls do not.
func TestOutsideChanges(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	outside := t.TempDir()
	mod := filepath.Join(outside, "go.mod")
	if err := os.WriteFile(mod, []byte("module x\n\nrequire (\n\tgolang.org/x/net v0.64.0\n)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := e.core.d.Store.AppendMessage(ctx, session.Message{ID: "msg_1", SessionID: s.ID, Role: session.RoleAssistant}); err != nil {
		t.Fatal(err)
	}
	n := 0
	tool := func(name, status string, input map[string]any) {
		n++
		data, _ := json.Marshal(map[string]any{"tool": name, "status": status, "input": input})
		id := "prt_" + string(rune('a'+n))
		if err := e.core.d.Store.UpsertPart(ctx, session.Part{ID: id, MessageID: "msg_1", SessionID: s.ID, Ordinal: int64(n), Type: "tool", Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	tool("edit", "completed", map[string]any{"path": mod, "oldString": "\tgolang.org/x/net v0.62.0", "newString": "\tgolang.org/x/net v0.64.0"})
	tool("write", "completed", map[string]any{"path": filepath.Join(outside, "new.txt"), "content": "a\nb\n"})
	tool("edit", "error", map[string]any{"path": filepath.Join(outside, "failed.txt"), "oldString": "x", "newString": "y"})
	tool("edit", "completed", map[string]any{"path": filepath.Join(e.dir, "inside.go"), "oldString": "x", "newString": "y"})

	sess, err := e.core.d.Store.GetSession(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := e.core.d.Store.Messages(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := e.core.outsideChanges(sess, msgs, "")
	if len(got) != 2 {
		t.Fatalf("changes = %+v", got)
	}
	m := got[0]
	if !m.Outside || m.Status != "modified" || m.Additions != 1 || m.Deletions != 1 || !strings.HasSuffix(m.Path, "/go.mod") {
		t.Fatalf("go.mod change = %+v", m)
	}
	if !strings.Contains(m.Patch, "@@ -4,1 +4,1 @@\n-\tgolang.org/x/net v0.62.0\n+\tgolang.org/x/net v0.64.0\n") {
		t.Fatalf("go.mod patch:\n%s", m.Patch)
	}
	if w := got[1]; w.Status != "added" || w.Additions != 2 || !strings.Contains(w.Patch, "+a\n+b\n") {
		t.Fatalf("write change = %+v", w)
	}
}
