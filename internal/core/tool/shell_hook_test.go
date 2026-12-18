package tool

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/hook"
)

func TestShellBeforeHookChangesEnvAndDir(t *testing.T) {
	sh := shellTool(t)
	sub := filepath.Join(sh.paths.Root(), "sub")
	ftWrite(t, filepath.Join(sub, "f"), "x")
	h := &hook.Runner{}
	h.Register(hook.ShellBefore, func(_ context.Context, ev *hook.Event) error {
		if ev.Shell.Command == "" || ev.Shell.Env["BELLU"] != "1" {
			t.Errorf("edit %+v", ev.Shell)
		}
		ev.Shell.Dir = sub
		ev.Shell.Env["HOOK_VAR"] = "set"
		delete(ev.Shell.Env, "AGENT")
		return nil
	})
	sh.Hooks = h
	res := ftRun(t, sh, map[string]any{"command": `echo "$(pwd):$HOOK_VAR:${AGENT:-none}"`})
	if res.IsError || res.Text != sub+":set:none" {
		t.Fatalf("got %+v", res)
	}
}
