//go:build !windows

package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/shell"
)

func bgShell(t *testing.T) (*Shell, *shell.Registry) {
	t.Helper()
	sh := shellTool(t)
	reg := shell.New(t.TempDir(), nil, nil)
	t.Cleanup(reg.CloseAll)
	sh.Registry = reg
	return sh, reg
}

func waitStatus(t *testing.T, reg *shell.Registry, id string, want shell.Status) shell.Info {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		info, err := reg.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if info.Status == want {
			return info
		}
		if time.Now().After(deadline) {
			t.Fatalf("shell %s status %s, want %s", id, info.Status, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func shellID(t *testing.T, res Result) string {
	t.Helper()
	id, _ := res.Metadata["shellID"].(string)
	if id == "" {
		t.Fatalf("no shellID in %+v", res)
	}
	return id
}

// Requirements 3.3, 3.7
func TestShellBackgroundReturnsBeforeExit(t *testing.T) {
	sh, reg := bgShell(t)
	start := time.Now()
	res := ftRun(t, sh, map[string]any{"command": "sleep 30", "background": true})
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("returned after %s", d)
	}
	if res.IsError || !strings.Contains(res.Text, "Command moved to the background (shell ID: ") ||
		!strings.HasSuffix(res.Text, BackgroundInstruction) {
		t.Fatalf("got %+v", res)
	}
	id := shellID(t, res)
	if res.Metadata["status"] != "running" || res.Metadata["pid"] == nil || res.Metadata["output"] == "" {
		t.Fatalf("metadata %+v", res.Metadata)
	}
	info := waitStatus(t, reg, id, shell.StatusRunning)
	if info.OutputFile != res.Metadata["output"] {
		t.Fatalf("output %v vs %v", info.OutputFile, res.Metadata["output"])
	}
}

// Requirements 3.4, 3.7
func TestShellTimeoutMovesToBackground(t *testing.T) {
	sh, reg := bgShell(t)
	res := ftRun(t, sh, map[string]any{"command": "echo before; sleep 1; echo after", "timeout": 100})
	if res.IsError || !strings.HasPrefix(res.Text, "Command moved to the background (shell ID: ") ||
		!strings.Contains(res.Text, BackgroundInstruction) {
		t.Fatalf("got %+v", res)
	}
	id := shellID(t, res)
	info := waitStatus(t, reg, id, shell.StatusExited)
	if info.ExitCode == nil || *info.ExitCode != 0 {
		t.Fatalf("exit %+v", info)
	}
	out, err := reg.Output(id, nil, 1024)
	if err != nil || !strings.Contains(out.Output, "before") || !strings.Contains(out.Output, "after") {
		t.Fatalf("output %+v %v", out, err)
	}
}

// Requirement 3.6
func TestShellBackgroundExplicitTimeoutStopsCommand(t *testing.T) {
	sh, reg := bgShell(t)
	res := ftRun(t, sh, map[string]any{"command": "sleep 30", "background": true, "timeout": 100})
	id := shellID(t, res)
	start := time.Now()
	deadline := start.Add(10 * time.Second)
	for {
		info, _ := reg.Get(id)
		if info.Status != shell.StatusRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("command still running after its timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("stopped after %s", d)
	}
}

// Requirement 3.8
func TestShellForegroundResultUnchangedWithRegistry(t *testing.T) {
	sh, _ := bgShell(t)
	res := ftRun(t, sh, map[string]any{"command": "echo hi", "timeout": 5000})
	if res.IsError || res.Text != "hi" || res.Metadata["exit"] != 0 {
		t.Fatalf("got %+v", res)
	}
	if _, ok := res.Metadata["shellID"]; ok {
		t.Fatalf("shellID in %+v", res.Metadata)
	}
	res = ftRun(t, sh, map[string]any{"command": "echo oops; exit 3"})
	if !res.IsError || res.Text != "oops\n\nExit code: 3" || res.Metadata["exit"] != 3 {
		t.Fatalf("got %+v", res)
	}
	if _, ok := res.Metadata["shellID"]; ok {
		t.Fatalf("shellID in %+v", res.Metadata)
	}
}

// Requirements 3.2 and 3.5: the clamp.
func TestClampForegroundTimeout(t *testing.T) {
	p := func(v int64) *int64 { return &v }
	cases := []struct {
		in   *int64
		want time.Duration
	}{
		{nil, 2 * time.Minute},
		{p(0), 2 * time.Minute},
		{p(-5), 2 * time.Minute},
		{p(1), time.Millisecond},
		{p(100), 100 * time.Millisecond},
		{p(600000), 10 * time.Minute},
		{p(600001), 10 * time.Minute},
		{p(1 << 40), 10 * time.Minute},
	}
	for _, c := range cases {
		if got := ClampForegroundTimeout(c.in); got != c.want {
			t.Errorf("clamp(%v) = %s, want %s", c.in, got, c.want)
		}
	}
}

// Feature: timeline-opencode-followups, Property 4: Foreground timeout clamp.
//
// **Validates: Requirements 3.2, 3.5**
func TestPropertyForegroundTimeoutClamp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var in *int64
		if rapid.Bool().Draw(t, "set") {
			v := rapid.Int64().Draw(t, "ms")
			in = &v
		}
		got := ClampForegroundTimeout(in)
		switch {
		case in == nil || *in <= 0:
			if got != 2*time.Minute {
				t.Fatalf("unset/non-positive %v: %s", in, got)
			}
		case *in <= 600000:
			if got != time.Duration(*in)*time.Millisecond {
				t.Fatalf("in range %d: %s", *in, got)
			}
		default:
			if got != 10*time.Minute {
				t.Fatalf("above cap %d: %s", *in, got)
			}
		}
	})
}

// Requirement 3.10
func TestShellBackgroundInvalidRegistersNothing(t *testing.T) {
	sh, reg := bgShell(t)
	fg := ftRun(t, sh, map[string]any{"command": "  ", "workdir": "."})
	bg := ftRun(t, sh, map[string]any{"command": "  ", "background": true})
	if !fg.IsError || fg.Text != bg.Text || bg.IsError != fg.IsError {
		t.Fatalf("empty: fg %+v bg %+v", fg, bg)
	}
	fg = ftRun(t, sh, map[string]any{"command": "echo x", "workdir": "missing-dir"})
	bg = ftRun(t, sh, map[string]any{"command": "echo x", "workdir": "missing-dir", "background": true})
	if !fg.IsError || fg.Text != bg.Text {
		t.Fatalf("workdir: fg %+v bg %+v", fg, bg)
	}
	if l := reg.List(""); len(l) != 0 {
		t.Fatalf("registered %+v", l)
	}
}

// Requirement 3.9
func TestShellHooksFireInBothModes(t *testing.T) {
	sh, reg := bgShell(t)
	var cmds []string
	h := &hook.Runner{}
	h.Register(hook.ShellBefore, func(_ context.Context, ev *hook.Event) error {
		cmds = append(cmds, ev.Shell.Command)
		ev.Shell.Env["HOOK_VAR"] = "set"
		return nil
	})
	sh.Hooks = h
	fg := ftRun(t, sh, map[string]any{"command": `echo "fg:$HOOK_VAR"`})
	if fg.Text != "fg:set" {
		t.Fatalf("fg %+v", fg)
	}
	bg := ftRun(t, sh, map[string]any{"command": `echo "bg:$HOOK_VAR"`, "background": true})
	id := shellID(t, bg)
	waitStatus(t, reg, id, shell.StatusExited)
	out, _ := reg.Output(id, nil, 1024)
	if !strings.Contains(out.Output, "bg:set") {
		t.Fatalf("bg output %q", out.Output)
	}
	if len(cmds) != 2 {
		t.Fatalf("hook fired %d times: %v", len(cmds), cmds)
	}
}

// Requirement 3.9
func TestShellTargetIdenticalInBothModes(t *testing.T) {
	sh, _ := bgShell(t)
	a, err1 := sh.Target(json.RawMessage(`{"command":"make build","workdir":"x"}`))
	b, err2 := sh.Target(json.RawMessage(`{"command":"make build","workdir":"x","background":true,"timeout":50}`))
	if err1 != nil || err2 != nil || a != b || a.Kind != TargetCommand || a.Value != "make build" {
		t.Fatalf("%+v %v / %+v %v", a, err1, b, err2)
	}
}

// Requirement 3.11
func TestShellCodeModeNeverBackgrounds(t *testing.T) {
	sh, reg := bgShell(t)
	ctx := WithCodeMode(context.Background())
	run := func(in map[string]any) Result {
		b, _ := json.Marshal(in)
		res, err := Invoke(ctx, sh, Call{Input: b})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := run(map[string]any{"command": "echo hi", "background": true})
	if res.IsError || res.Text != "hi" || res.Metadata["shellID"] != nil {
		t.Fatalf("background flag: %+v", res)
	}
	res = run(map[string]any{"command": "sleep 30", "timeout": 100})
	if !res.IsError || res.Metadata["timeout"] != true || res.Metadata["shellID"] != nil {
		t.Fatalf("timeout: %+v", res)
	}
	if l := reg.List(""); len(l) != 0 {
		t.Fatalf("registered %+v", l)
	}
}
