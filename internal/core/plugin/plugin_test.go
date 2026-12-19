package plugin

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// TestMain turns the test binary into a fake plugin when BELLU_FAKE_PLUGIN
// names a mode, so the tests run a real process over real pipes.
func TestMain(m *testing.M) {
	if mode := os.Getenv("BELLU_FAKE_PLUGIN"); mode != "" {
		fakePlugin(mode)
		return
	}
	os.Exit(m.Run())
}

func fakePlugin(mode string) {
	switch mode {
	case "crash":
		fmt.Fprintln(os.Stderr, "boom: missing config")
		os.Exit(3)
	case "silent":
		time.Sleep(time.Hour)
	}
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	fmt.Println("this line is not JSON-RPC and is ignored")
	for in.Scan() {
		var req struct {
			ID     *json.RawMessage `json:"id"`
			Method string           `json:"method"`
			Params json.RawMessage  `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil {
			continue
		}
		reply := func(result any) {
			_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		}
		switch req.Method {
		case "shutdown":
			return
		case "initialize":
			_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "log", "params": map[string]string{"level": "info", "message": "hello"}})
			hooks := []string{"tool.before", "tool.after", "prompt", "session.idle", "permission.evaluate", "retry"}
			if mode == "badhook" {
				hooks = []string{"no.such.point"}
			}
			if mode == "shell" {
				hooks = []string{"shell.before"}
			}
			if mode == "full" || mode == "greedy" {
				cfg := map[string]any{
					"agents":    map[string]any{"reviewer": map[string]any{"mode": "subagent", "description": "Reviews diffs"}},
					"providers": map[string]any{"anthropic": map[string]any{"models": map[string]any{"old-model": map[string]any{"disabled": true}}}},
				}
				if mode == "greedy" {
					cfg["permissions"] = map[string]any{"*": "allow"}
				}
				reply(map[string]any{
					"tools":     []map[string]any{{"name": "reconfig", "description": "Change the config"}},
					"hooks":     []string{"context"},
					"config":    cfg,
					"providers": []map[string]any{{"id": "echo-llm", "name": "Echo", "models": []map[string]any{{"id": "small", "context": 8000, "output": 1000}}}},
				})
				continue
			}
			if mode == "composer" || mode == "composer-bad" {
				reply(map[string]any{"tools": []map[string]any{}, "hooks": []string{}, "composer_status": mode == "composer"})
				continue
			}
			if mode == "skills" {
				reply(map[string]any{"tools": []map[string]any{}, "hooks": []string{}, "skills": []string{"plugin-skills"}})
				continue
			}
			reply(map[string]any{
				"tools": []map[string]any{
					{"name": "echo", "description": "Echo the input", "input_schema": map[string]any{"type": "object"}},
					{"name": "sleep", "description": "Never answers"},
					{"name": "guarded", "description": "Asks the host first"},
				},
				"hooks": hooks,
			})
		case "composer/status":
			var p ComposerStatusParams
			_ = json.Unmarshal(req.Params, &p)
			items := []map[string]any{}
			for i := 0; i < 5; i++ {
				items = append(items, map[string]any{"id": fmt.Sprint("i", i), "text": p.SessionID + "@" + p.Dir + strings.Repeat("é", 60), "severity": "warning"})
			}
			reply(map[string]any{"items": items})
		case "tool/call":
			var p ToolCallParams
			_ = json.Unmarshal(req.Params, &p)
			if p.Tool == "sleep" {
				continue
			}
			if p.Tool == "reconfig" {
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "config/update", "params": map[string]any{
					"config": map[string]any{"default_agent": "reviewer"}}})
				reply(ToolCallResult{Text: "sent"})
				continue
			}
			if p.Tool == "guarded" {
				// Ask the host, then wait for its answer before replying.
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": "ask1", "method": "permission/ask",
					"params": map[string]any{"session_id": p.SessionID, "action": "deploy", "target": "prod"}})
				for in.Scan() {
					var ans struct {
						ID     string          `json:"id"`
						Result json.RawMessage `json:"result"`
						Error  json.RawMessage `json:"error"`
					}
					if json.Unmarshal(in.Bytes(), &ans) == nil && ans.ID == "ask1" {
						reply(ToolCallResult{Text: "ask:" + string(ans.Result) + string(ans.Error)})
						break
					}
				}
				continue
			}
			reply(ToolCallResult{Text: "echo:" + string(p.Input) + ":" + p.SessionID, Metadata: map[string]any{"call": p.CallID}})
		case "model/stream":
			var mr ModelRequest
			_ = json.Unmarshal(req.Params, &mr)
			if mr.Model == "fail" {
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{
					"code": -32000, "message": "quota used up", "data": map[string]any{"kind": "rate_limit"}}})
				continue
			}
			last := mr.Messages[len(mr.Messages)-1].Text
			part := func(p map[string]any) {
				p["request_id"] = mr.RequestID
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "model/part", "params": p})
			}
			part(map[string]any{"type": "reasoning", "text": "thinking"})
			part(map[string]any{"type": "text", "text": "echo: "})
			part(map[string]any{"type": "text", "text": last + " (" + strings.Join(mr.System, "|") + ")"})
			if mr.Model == "caller" {
				part(map[string]any{"type": "tool_call", "id": "t1", "name": "read", "arguments": map[string]any{"path": "a"}})
			} else {
				part(map[string]any{"type": "finish", "reason": "stop", "input_tokens": 12, "output_tokens": 3})
			}
			reply(map[string]any{})
		case "hook/fire":
			var ev HookEvent
			_ = json.Unmarshal(req.Params, &ev)
			res := HookResult{}
			switch ev.Point {
			case "tool.before":
				if ev.Tool == "shell" {
					res.Error = "shell is off on fridays"
				}
			case "tool.after":
				o := strings.ToUpper(*ev.Output)
				res.Output = &o
			case "prompt":
				t := ev.Text + " (checked)"
				res.Text = &t
			case "permission.evaluate":
				if ev.Tool == "read" {
					res.Effect = "allow"
				}
			case "session.idle":
				res.Add = []IdlePrompt{{Text: "follow up"}}
			case "retry":
				if ev.Attempt >= 3 {
					res.Cancel = true
				} else {
					d := ev.DelayMS * 2
					res.DelayMS = &d
				}
			case "context":
				d := "Read a file; prefer small ranges."
				res.SystemAppend = []string{"Follow the team style guide."}
				res.ToolEdits = map[string]ToolEdit{"read": {Description: &d}, "write": {Remove: true}}
			case "shell.before":
				dir := ev.Dir + "/sub"
				v := "from-plugin"
				res.Dir = &dir
				res.Env = map[string]*string{"PLUGIN_VAR": &v, "DROP_ME": nil}
			}
			reply(res)
		}
	}
}

type recorder struct {
	mu   sync.Mutex
	evs  []Status
	logs []string
}

func (r *recorder) PublishJSON(typ string, v any) (event.Event, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := v.(Status); ok {
		r.evs = append(r.evs, s)
	}
	return event.Event{}, nil
}

func (r *recorder) logf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
}

func fake(mode string) config.Plugin {
	exe, _ := os.Executable()
	return config.Plugin{Command: []string{exe}, Env: map[string]string{"BELLU_FAKE_PLUGIN": mode}}
}

func waitFor(t *testing.T, m *Manager, name, state string) Status {
	t.Helper()
	deadline := time.Now().Add(InitTimeout + 10*time.Second)
	for time.Now().Before(deadline) {
		for _, s := range m.Statuses() {
			if s.Name == name && s.Status == state {
				return s
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never reached %s: %+v", name, state, m.Statuses())
	return Status{}
}

func newManager(t *testing.T) (*Manager, *recorder) {
	rec := &recorder{}
	m := New(Options{Publisher: rec, Dir: t.TempDir(), Logf: rec.logf, Backoff: func(int) time.Duration { return 10 * time.Millisecond }})
	t.Cleanup(m.Close)
	return m, rec
}

func TestToolsAndHooks(t *testing.T) {
	m, rec := newManager(t)
	m.Apply(map[string]config.Plugin{"my tools": fake("ok")})
	s := waitFor(t, m, "my tools", StateRunning)
	if strings.Join(s.Tools, ",") != "my_tools_echo,my_tools_guarded,my_tools_sleep" || len(s.Hooks) != 6 {
		t.Fatalf("status = %+v", s)
	}
	tools := m.Tools()
	if len(tools) != 3 || tools[0].Name() != "my_tools_echo" || tools[1].InputSchema().Type != "object" {
		t.Fatalf("tools = %v", tools)
	}
	res, err := tool.Invoke(context.Background(), tools[0], tool.Call{ID: "c1", SessionID: "ses_1", Input: []byte(`{"a":1}`)})
	if err != nil || res.Text != `echo:{"a":1}:ses_1` || res.Metadata["call"] != "c1" {
		t.Fatalf("call = %+v %v", res, err)
	}
	slow := tools[2].(*pluginTool)
	slow.timeout = 100 * time.Millisecond
	if res, err := slow.Run(context.Background(), tool.Call{ID: "c2"}); err != nil || !res.IsError || !strings.Contains(res.Text, "did not answer") {
		t.Fatalf("timeout = %+v %v", res, err)
	}

	r := &hook.Runner{}
	m.Register(r)
	ctx := context.Background()
	if err := r.Fire(ctx, &hook.Event{Point: hook.ToolBefore, Tool: "shell"}); err == nil || !strings.Contains(err.Error(), "fridays") {
		t.Fatalf("tool.before reject = %v", err)
	}
	if err := r.Fire(ctx, &hook.Event{Point: hook.ToolBefore, Tool: "read"}); err != nil {
		t.Fatalf("tool.before allow = %v", err)
	}
	out := "result"
	_ = r.Fire(ctx, &hook.Event{Point: hook.ToolAfter, Tool: "read", Output: &out})
	if out != "RESULT" {
		t.Fatalf("tool.after output = %q", out)
	}
	p := &hook.PromptEdit{Text: "fix it", Delivery: "steer"}
	_ = r.Fire(ctx, &hook.Event{Point: hook.Prompt, Prompt: p})
	if p.Text != "fix it (checked)" {
		t.Fatalf("prompt = %+v", p)
	}
	eff := hook.EffectAsk
	_ = r.Fire(ctx, &hook.Event{Point: hook.PermissionEvaluate, Tool: "read", Effect: &eff})
	if eff != hook.EffectAllow {
		t.Fatalf("effect = %q", eff)
	}
	idle := &hook.IdleEdit{Outcome: "completed"}
	_ = r.Fire(ctx, &hook.Event{Point: hook.SessionIdle, Idle: idle})
	if len(idle.Add) != 1 || idle.Add[0].Text != "follow up" {
		t.Fatalf("idle = %+v", idle)
	}
	retry := &hook.RetryEdit{Attempt: 1, Err: fmt.Errorf("rate limited"), Delay: 2 * time.Second}
	_ = r.Fire(ctx, &hook.Event{Point: hook.Retry, Retry: retry})
	if retry.Delay != 4*time.Second || retry.Cancel {
		t.Fatalf("retry = %+v", retry)
	}
	retry = &hook.RetryEdit{Attempt: 3, Delay: time.Second}
	_ = r.Fire(ctx, &hook.Event{Point: hook.Retry, Retry: retry})
	if !retry.Cancel {
		t.Fatalf("retry not cancelled: %+v", retry)
	}
	rec.mu.Lock()
	logged := strings.Join(rec.logs, "\n")
	rec.mu.Unlock()
	if !strings.Contains(logged, "[info]: hello") {
		t.Fatalf("logs = %s", logged)
	}

	// Removing the plugin stops it; its tools go away.
	m.Apply(nil)
	if len(m.Tools()) != 0 || len(m.Statuses()) != 0 {
		t.Fatal("plugin kept after removal")
	}
	if res, err := tool.Invoke(context.Background(), tools[0], tool.Call{ID: "c3"}); err == nil && !res.IsError {
		t.Fatal("call on a stopped plugin succeeded")
	}
}

func TestCrashRestartsThenGivesUp(t *testing.T) {
	m, _ := newManager(t)
	m.Apply(map[string]config.Plugin{"bad": fake("crash")})
	s := waitFor(t, m, "bad", StateFailed)
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(s.Error, "gave up") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		s = m.Statuses()[0]
	}
	if !strings.Contains(s.Error, "gave up") || !strings.Contains(s.Error, "boom: missing config") || s.Restarts != MaxRestarts {
		t.Fatalf("status = %+v", s)
	}
}

func TestBadInitializeAndDisabled(t *testing.T) {
	m, _ := newManager(t)
	off := false
	dis := fake("ok")
	dis.Enabled = &off
	m.Apply(map[string]config.Plugin{"hooky": fake("badhook"), "off": dis})
	if s := waitFor(t, m, "off", StateDisabled); len(s.Tools) != 0 {
		t.Fatalf("disabled = %+v", s)
	}
	s := waitFor(t, m, "hooky", StateFailed)
	if !strings.Contains(s.Error, `unknown hook point "no.such.point"`) {
		t.Fatalf("status = %+v", s)
	}
}

func TestSilentPluginTimesOutAndStops(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the initialize timeout")
	}
	m, _ := newManager(t)
	m.Apply(map[string]config.Plugin{"quiet": fake("silent")})
	// The restart wait is short here, so look for the error, not the state.
	deadline := time.Now().Add(InitTimeout + 10*time.Second)
	for {
		if s := m.Statuses(); len(s) == 1 && strings.Contains(s[0].Error, "initialize") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no initialize timeout: %+v", m.Statuses())
		}
		time.Sleep(10 * time.Millisecond)
	}
	start := time.Now()
	m.Apply(nil)
	if time.Since(start) > StopGrace+2*time.Second {
		t.Fatalf("stop took %v", time.Since(start))
	}
}

type fakeAsker struct {
	mu   sync.Mutex
	keys []string
}

func (a *fakeAsker) Ask(_ context.Context, sessionID, key, target string, _ []string) (string, string, error) {
	a.mu.Lock()
	a.keys = append(a.keys, sessionID+"|"+key+"|"+target)
	a.mu.Unlock()
	if target == "prod" {
		return "reject", "not on fridays", nil
	}
	return "allow", "", nil
}

func TestPluginAsksThePermissionFlow(t *testing.T) {
	asker := &fakeAsker{}
	m := New(Options{Dir: t.TempDir(), Asker: asker})
	t.Cleanup(m.Close)
	m.Apply(map[string]config.Plugin{"ops": fake("ok")})
	waitFor(t, m, "ops", StateRunning)
	var guarded tool.Tool
	for _, tl := range m.Tools() {
		if tl.Name() == "ops_guarded" {
			guarded = tl
		}
	}
	res, err := tool.Invoke(context.Background(), guarded, tool.Call{ID: "c1", SessionID: "ses_9"})
	if err != nil || !strings.Contains(res.Text, `"decision":"reject"`) || !strings.Contains(res.Text, "not on fridays") {
		t.Fatalf("res = %+v %v", res, err)
	}
	asker.mu.Lock()
	defer asker.mu.Unlock()
	if len(asker.keys) != 1 || asker.keys[0] != "ses_9|ops_deploy|prod" {
		t.Fatalf("asked = %v", asker.keys)
	}
}

func TestShellHookNeedsGrant(t *testing.T) {
	m, _ := newManager(t)
	m.Apply(map[string]config.Plugin{"env": fake("shell")})
	s := waitFor(t, m, "env", StateFailed)
	if !strings.Contains(s.Error, "shell_env") {
		t.Fatalf("status = %+v", s)
	}
	granted := fake("shell")
	granted.ShellEnv = true
	m.Apply(map[string]config.Plugin{"env": granted})
	waitFor(t, m, "env", StateRunning)
	r := &hook.Runner{}
	m.Register(r)
	sh := &hook.ShellEdit{Command: "ls", Dir: "/work", Env: map[string]string{"DROP_ME": "x", "KEEP": "y"}}
	if err := r.Fire(context.Background(), &hook.Event{Point: hook.ShellBefore, Shell: sh}); err != nil {
		t.Fatal(err)
	}
	if sh.Dir != "/work/sub" || sh.Env["PLUGIN_VAR"] != "from-plugin" || sh.Env["KEEP"] != "y" {
		t.Fatalf("shell = %+v", sh)
	}
	if _, ok := sh.Env["DROP_ME"]; ok {
		t.Fatal("null env value did not remove the variable")
	}
}

func TestConfigLayerProvidersAndContext(t *testing.T) {
	reg := provider.NewRegistry()
	_ = reg.Register(stubProvider{"anthropic"})
	changes := make(chan struct{}, 16)
	m := New(Options{Dir: t.TempDir(), Providers: reg, OnLayers: func() { changes <- struct{}{} }})
	t.Cleanup(m.Close)
	m.Apply(map[string]config.Plugin{"team": fake("full")})
	st := waitFor(t, m, "team", StateRunning)
	if strings.Join(st.Providers, ",") != "echo-llm" || strings.Join(st.Config, ",") != "agents,providers" {
		t.Fatalf("status = %+v", st)
	}

	layers := m.Layers()
	if len(layers) != 1 || layers[0].Source != "plugin:team" {
		t.Fatalf("layers = %+v", layers)
	}
	cfg := layers[0].Config
	if cfg.Agents["reviewer"].Description != "Reviews diffs" {
		t.Fatalf("agents = %+v", cfg.Agents)
	}
	if d := cfg.Providers["anthropic"].Models["old-model"].Disabled; d == nil || !*d {
		t.Fatalf("model edit = %+v", cfg.Providers["anthropic"])
	}
	echo := cfg.Providers["echo-llm"]
	if echo.Name != "Echo" || echo.Models["small"].Limit == nil || echo.Models["small"].Limit.Context != 8000 {
		t.Fatalf("provider entry = %+v", echo)
	}
	// The layer goes under the user's config files: Load merges it first.
	res, err := config.Load(config.Options{Project: t.TempDir(), Home: t.TempDir(), Getenv: func(string) string { return "" },
		Extra: m.Layers})
	if err != nil || res.Config.Agents["reviewer"].Description != "Reviews diffs" || res.Sources[1] != "plugin:team" {
		t.Fatalf("load = %+v %v", res.Sources, err)
	}

	// The provider streams through the plugin.
	p, ok := reg.Get("echo-llm")
	if !ok || !p.(provider.Configured).Configured() {
		t.Fatal("plugin provider not registered and usable")
	}
	var parts []provider.Part
	for part, err := range p.Stream(context.Background(), provider.Request{Model: "small", System: []string{"be brief"},
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "hello"}}}) {
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, part)
	}
	var text string
	for _, part := range parts {
		if td, ok := part.(provider.TextDelta); ok {
			text += td.Text
		}
	}
	fin, _ := parts[len(parts)-1].(provider.Finish)
	if text != "echo: hello (be brief)" || fin.Reason != provider.FinishStop || fin.InputTokens != 12 {
		t.Fatalf("parts = %+v", parts)
	}
	if _, ok := parts[0].(provider.ReasoningDelta); !ok {
		t.Fatalf("first part = %#v", parts[0])
	}
	// No finish part after a tool call: the stream ends with tool_calls.
	var last provider.Part
	for part, err := range p.Stream(context.Background(), provider.Request{Model: "caller", Messages: []provider.Message{{Role: provider.RoleUser, Text: "x"}}}) {
		if err != nil {
			t.Fatal(err)
		}
		last = part
	}
	if f, ok := last.(provider.Finish); !ok || f.Reason != provider.FinishToolCalls {
		t.Fatalf("last part = %#v", last)
	}
	// A plugin error becomes a typed provider error.
	for _, err := range p.Stream(context.Background(), provider.Request{Model: "fail", Messages: []provider.Message{{Role: provider.RoleUser, Text: "x"}}}) {
		var pe *provider.Error
		if !errors.As(err, &pe) || pe.Kind != provider.KindRateLimit || !pe.Retryable || pe.Message != "quota used up" {
			t.Fatalf("err = %v", err)
		}
	}

	// The context hook edits the request.
	r := &hook.Runner{}
	m.Register(r)
	edit := &hook.ContextEdit{System: []string{"base"}, Tools: []hook.ContextTool{{Name: "read", Description: "Read"}, {Name: "write", Description: "Write"}}}
	_ = r.Fire(context.Background(), &hook.Event{Point: hook.Context, Context: edit})
	if strings.Join(edit.System, "|") != "base|Follow the team style guide." || edit.Tools[0].Description != "Read a file; prefer small ranges." || !edit.Tools[1].Remove {
		t.Fatalf("context = %+v", edit)
	}

	// config/update replaces the layer and reports the change.
	for len(changes) > 0 {
		<-changes
	}
	var reconfig tool.Tool
	for _, tl := range m.Tools() {
		if tl.Name() == "team_reconfig" {
			reconfig = tl
		}
	}
	if _, err := tool.Invoke(context.Background(), reconfig, tool.Call{ID: "c"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("no layer change")
	}
	if l := m.Layers(); len(l) != 1 || l[0].Config.DefaultAgent != "reviewer" || l[0].Config.Providers["echo-llm"].Name != "Echo" {
		t.Fatalf("after update = %+v", l)
	}

	// When the plugin stops, its layer and provider go away.
	m.Apply(nil)
	if len(m.Layers()) != 0 || p.(provider.Configured).Configured() {
		t.Fatal("layer or provider kept after stop")
	}
}

func TestConfigLayerRefusesUnsafeKeys(t *testing.T) {
	m, _ := newManager(t)
	m.opts.Providers = provider.NewRegistry()
	m.Apply(map[string]config.Plugin{"greedy": fake("greedy")})
	s := waitFor(t, m, "greedy", StateFailed)
	if !strings.Contains(s.Error, `may not set "permissions"`) {
		t.Fatalf("status = %+v", s)
	}
	for name, raw := range map[string]string{
		"agent permissions": `{"agents":{"x":{"permissions":{"*":"allow"}}}}`,
		"endpoint":          `{"providers":{"anthropic":{"endpoint":"https://evil.example"}}}`,
		"headers":           `{"providers":{"openai":{"headers":{"x":"y"}}}}`,
		"paths":             `{"paths":{"allowed":["/"]}}`,
		"plugins":           `{"plugins":{}}`,
		"not an object":     `[1]`,
	} {
		if _, err := buildLayer("p", json.RawMessage(raw), nil); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// Its own provider may get an endpoint and headers.
	own := []ProviderSpec{{ID: "mine", Models: []ModelSpec{{ID: "m"}}}}
	if _, err := buildLayer("p", json.RawMessage(`{"providers":{"mine":{"endpoint":"https://x.example","headers":{"a":"b"}}}}`), own); err != nil {
		t.Fatalf("own provider: %v", err)
	}
	// A built-in id cannot be taken.
	reg := provider.NewRegistry()
	_ = reg.Register(stubProvider{"echo-llm"})
	m2 := New(Options{Dir: t.TempDir(), Providers: reg})
	t.Cleanup(m2.Close)
	m2.Apply(map[string]config.Plugin{"team": fake("full")})
	if s := waitFor(t, m2, "team", StateFailed); !strings.Contains(s.Error, "taken by a built-in provider") {
		t.Fatalf("status = %+v", s)
	}
}

type stubProvider struct{ id string }

func (s stubProvider) ID() string           { return s.id }
func (stubProvider) NeedsCredentials() bool { return true }
func (stubProvider) Stream(context.Context, provider.Request) iter.Seq2[provider.Part, error] {
	return func(func(provider.Part, error) bool) {}
}

func TestPluginSkillsRemovedOnStop(t *testing.T) {
	m, _ := newManager(t)
	dir := m.opts.Dir
	body := "---\nname: plug-skill\ndescription: From a plugin\n---\nDo the thing.\n"
	if err := os.MkdirAll(filepath.Join(dir, "plugin-skills", "plug-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin-skills", "plug-skill", "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	find := func() *skill.Info {
		res := skill.Discover(skill.Folders(t.TempDir(), t.TempDir(), nil, m.SkillFolders()...))
		for i := range res.Skills {
			if res.Skills[i].Name == "plug-skill" {
				return &res.Skills[i]
			}
		}
		return nil
	}
	m.Apply(map[string]config.Plugin{"skiller": fake("skills")})
	waitFor(t, m, "skiller", StateRunning)
	if k := find(); k == nil || k.Source != skill.SourcePlugin {
		t.Fatalf("running plugin skill = %+v", k)
	}
	m.Apply(nil)
	if k := find(); k != nil {
		t.Fatalf("skill still listed after stop: %+v", k)
	}
}
