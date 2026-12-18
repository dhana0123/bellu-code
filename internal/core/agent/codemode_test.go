package agent_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// lookup is a fake MCP-style tool that answers {"id": <input id>, "ok": true}.
type lookup struct {
	name string
	runs atomic.Int32
}

func (l *lookup) Name() string        { return l.name }
func (l *lookup) Description() string { return "Look a thing up by id" }
func (l *lookup) InputSchema() *jsonschema.Schema {
	return &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{"id": {Type: "integer"}}, Required: []string{"id"}}
}
func (l *lookup) Target(json.RawMessage) (tool.Target, error) {
	return tool.Target{Kind: tool.TargetName, Value: "thing"}, nil
}
func (l *lookup) Run(_ context.Context, c tool.Call) (tool.Result, error) {
	l.runs.Add(1)
	var in struct{ ID int }
	_ = json.Unmarshal(c.Input, &in)
	b, _ := json.Marshal(map[string]any{"id": in.ID, "ok": true})
	return tool.Result{Text: string(b)}, nil
}

func names(ts []tool.Tool) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Name())
	}
	return out
}

func codemodeBox(t *testing.T, perms config.Permissions, hooks *hook.Runner, wrapped ...tool.Tool) (*agent.Toolbox, *tool.Codemode) {
	t.Helper()
	pm := permission.New(nil, perms)
	box := &agent.Toolbox{Permissions: pm, Hooks: hooks}
	cm := tool.NewCodemode(&agent.Codemode{Box: box})
	box.Source = func() []tool.Tool { return []tool.Tool{cm} }
	box.Wrapped = func() []tool.Tool { return wrapped }
	return box, cm
}

func runCode(t *testing.T, box *agent.Toolbox, code string) (agent.ToolOutput, error) {
	t.Helper()
	in, _ := json.Marshal(map[string]string{"code": code})
	ctx := agent.WithCallScope(context.Background(), agent.CallScope{SessionID: "ses_1", Agent: "build"})
	return box.Run(ctx, provider.ToolCall{ID: "c1", Name: tool.CodemodeName, Arguments: in}, nil)
}

func TestCodemodeCallsWrappedToolsThroughToolbox(t *testing.T) {
	lk := &lookup{name: "db_lookup"}
	var before, after atomic.Int32
	hooks := &hook.Runner{}
	hooks.Register(hook.ToolBefore, func(_ context.Context, ev *hook.Event) error {
		if ev.Tool == "db_lookup" {
			before.Add(1)
			if !strings.HasPrefix(ev.CallID, "c1.") {
				t.Errorf("wrapped call id = %q", ev.CallID)
			}
		}
		return nil
	})
	hooks.Register(hook.ToolAfter, func(_ context.Context, ev *hook.Event) error {
		if ev.Tool == "db_lookup" {
			after.Add(1)
		}
		return nil
	})
	box, _ := codemodeBox(t, config.Permissions{"*": {Action: config.ActionAllow}}, hooks, lk)
	out, err := runCode(t, box, `
let found = 0
for (const id of [1, 2, 3]) {
  const r = await tools.db_lookup({id})
  if (r.ok) found++
}
console.log("checked", found)
return {found}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, `{"found":3}`) || !strings.Contains(out.Text, "checked 3") {
		t.Fatalf("text = %q", out.Text)
	}
	if lk.runs.Load() != 3 || before.Load() != 3 || after.Load() != 3 {
		t.Fatalf("runs %d before %d after %d", lk.runs.Load(), before.Load(), after.Load())
	}
}

func TestCodemodeChecksWrappedToolUnderItsOwnKey(t *testing.T) {
	lk := &lookup{name: "db_lookup"}
	// codemode is allowed, the wrapped tool is denied.
	perms := config.Permissions{"codemode": {Action: config.ActionAllow}, "db_lookup": {Action: config.ActionDeny}}
	box, _ := codemodeBox(t, perms, nil, lk)
	out, err := runCode(t, box, `
try { await tools.db_lookup({id: 1}); return "ran" } catch (e) { return e.message }`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, "permission denied for db_lookup") || lk.runs.Load() != 0 {
		t.Fatalf("text = %q, runs = %d", out.Text, lk.runs.Load())
	}
	// The codemode call itself is checked under "codemode".
	box, _ = codemodeBox(t, config.Permissions{"codemode": {Action: config.ActionDeny}, "*": {Action: config.ActionAllow}}, nil, lk)
	if _, err := runCode(t, box, `1`); err != agent.ErrDenied {
		t.Fatalf("err = %v, want denied", err)
	}
}

func TestCodemodeErrorsAreErrorResults(t *testing.T) {
	box, _ := codemodeBox(t, config.Permissions{"*": {Action: config.ActionAllow}}, nil, &lookup{name: "db_lookup"})
	_, err := runCode(t, box, "const a = 1\nnull.x")
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("err = %v", err)
	}
}

func TestCodemodeOfferedOnlyWithWrappedTools(t *testing.T) {
	box, cm := codemodeBox(t, nil, nil)
	if cm.Offered() || len(box.Specs()) != 0 {
		t.Fatal("codemode offered without wrapped tools")
	}
	box, cm = codemodeBox(t, nil, nil, &lookup{name: "db_lookup"})
	specs := box.Specs()
	if !cm.Offered() || len(specs) != 1 || !strings.Contains(specs[0].Description, "tools.db_lookup({id: integer})") {
		t.Fatalf("specs = %+v", specs)
	}
}

func TestSplitCodemode(t *testing.T) {
	read, shell, cm := &lookup{name: "read"}, &lookup{name: "shell"}, &lookup{name: "codemode"}
	m1, m2 := &lookup{name: "gh_issue"}, &lookup{name: "gh_pr"}
	builtin, mcp := []tool.Tool{read, shell, cm}, []tool.Tool{m1, m2}

	direct, wrapped := agent.SplitCodemode(config.Config{}, builtin, mcp)
	if !reflect.DeepEqual(names(direct), []string{"read", "shell", "codemode"}) || !reflect.DeepEqual(names(wrapped), []string{"gh_issue", "gh_pr"}) {
		t.Fatalf("default: %v %v", names(direct), names(wrapped))
	}
	off, no := false, false
	direct, wrapped = agent.SplitCodemode(config.Config{Codemode: &config.Codemode{Enabled: &off}}, builtin, mcp)
	if len(wrapped) != 0 || len(direct) != 5 {
		t.Fatalf("off: %v %v", names(direct), names(wrapped))
	}
	cfg := config.Config{Codemode: &config.Codemode{MCP: &no, Tools: []string{"shell", "codemode", "gh_pr"}}}
	direct, wrapped = agent.SplitCodemode(cfg, builtin, mcp)
	if !reflect.DeepEqual(names(direct), []string{"read", "codemode", "gh_issue"}) || !reflect.DeepEqual(names(wrapped), []string{"shell", "gh_pr"}) {
		t.Fatalf("named: %v %v", names(direct), names(wrapped))
	}
}

func TestDefaultToolsMatchBuiltinNames(t *testing.T) {
	if !reflect.DeepEqual(agent.DefaultTools, tool.BuiltinNames) {
		t.Fatalf("agent.DefaultTools %v != tool.BuiltinNames %v", agent.DefaultTools, tool.BuiltinNames)
	}
}
