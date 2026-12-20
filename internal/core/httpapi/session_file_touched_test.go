package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// A file outside the session folder opens in the viewer only after the
// session's own read, write or edit call on it completed.
func TestSessionFileOutsideButTouched(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	outside := t.TempDir()
	edited := filepath.Join(outside, "go.mod")
	rejected := filepath.Join(outside, "denied.txt")
	other := filepath.Join(outside, "other.txt")
	for _, p := range []string{edited, rejected, other} {
		if err := os.WriteFile(p, []byte("module x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if err := e.core.d.Store.AppendMessage(ctx, session.Message{ID: "msg_1", SessionID: s.ID, Role: session.RoleAssistant}); err != nil {
		t.Fatal(err)
	}
	tool := func(id, name, status, path string) {
		data, _ := json.Marshal(map[string]any{"tool": name, "status": status, "input": map[string]any{"path": path}})
		if err := e.core.d.Store.UpsertPart(ctx, session.Part{ID: id, MessageID: "msg_1", SessionID: s.ID, Type: "tool", Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	tool("prt_1", "edit", "completed", edited)
	tool("prt_2", "write", "error", rejected)
	tool("prt_3", "shell", "completed", other)

	if code, f := fileGet(e, s.ID, edited); code != 200 || f.Content != "module x\n" {
		t.Fatalf("edited outside file: %d %+v", code, f)
	}
	for _, p := range []string{rejected, other, "/etc/passwd"} {
		if code, _ := fileGet(e, s.ID, p); code != 403 {
			t.Fatalf("%s: %d, want 403", p, code)
		}
	}
	// Another session cannot use this session's calls.
	s2 := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	if code, _ := fileGet(e, s2.ID, edited); code != 403 {
		t.Fatalf("other session: %d, want 403", code)
	}
}
