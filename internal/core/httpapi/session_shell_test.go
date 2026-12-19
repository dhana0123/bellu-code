package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

func shellEnv(t *testing.T, rules config.Permissions) (*env, SessionInfo) {
	e := newEnv(t)
	pm := permission.New(nil, rules)
	e.core.d.Permissions = pm
	paths, err := tool.NewPaths(e.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.core.d.Runner.Tools = agent.NewToolbox(pm, tool.NewShell(paths))
	return e, decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
}

func TestSessionShellStoresBothMessages(t *testing.T) {
	e, s := shellEnv(t, config.Permissions{"*": {Action: config.ActionAllow}})
	rec := e.do("POST", "/api/session/"+s.ID+"/shell", `{"command":"echo hi-there"}`)
	if rec.Code != 200 {
		t.Fatalf("shell: %d %s", rec.Code, rec.Body)
	}
	res := decode[SessionShellResponse](t, rec)
	msgs, err := e.core.d.Store.Messages(t.Context(), s.ID)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages = %d %v", len(msgs), err)
	}
	u, a := msgs[0], msgs[1]
	if u.Message.ID != res.UserMessageID || u.Message.Role != session.RoleUser || len(u.Parts) != 1 ||
		!strings.Contains(string(u.Parts[0].Data), `"!echo hi-there"`) {
		t.Fatalf("user message = %+v", u)
	}
	if a.Message.ID != res.AssistantMessageID || a.Message.Role != session.RoleAssistant || len(a.Parts) != 1 || a.Parts[0].Type != session.PartTool {
		t.Fatalf("assistant message = %+v", a)
	}
	var d map[string]any
	if err := json.Unmarshal(a.Parts[0].Data, &d); err != nil {
		t.Fatal(err)
	}
	if d["tool"] != "shell" || d["status"] != "completed" || !strings.Contains(d["output"].(string), "hi-there") {
		t.Fatalf("tool part = %v", d)
	}
	if rec := e.do("POST", "/api/session/"+s.ID+"/shell", `{"command":"  "}`); rec.Code != 400 {
		t.Fatalf("empty: %d", rec.Code)
	}
}

func TestSessionShellDeniedAppendsNothing(t *testing.T) {
	e, s := shellEnv(t, config.Permissions{"shell": {Action: config.ActionDeny}})
	rec := e.do("POST", "/api/session/"+s.ID+"/shell", `{"command":"echo hi"}`)
	if rec.Code != 403 {
		t.Fatalf("denied: %d %s", rec.Code, rec.Body)
	}
	if msgs, _ := e.core.d.Store.Messages(t.Context(), s.ID); len(msgs) != 0 {
		t.Fatalf("messages appended: %d", len(msgs))
	}
}

func TestSessionShellBusyIs409(t *testing.T) {
	e := newEnv(t)
	g := &gate{started: make(chan struct{}), release: make(chan struct{})}
	e.core.d.Runner.Tools = g
	e.core.d.Runner.Provider = fake.New(
		fake.Turn{Parts: []provider.Part{
			provider.ToolCall{ID: "c1", Name: "read", Arguments: []byte(`{}`)},
			provider.Finish{Reason: provider.FinishToolCalls},
		}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}},
	)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	base := "/api/session/" + s.ID
	if rec := e.do("POST", base+"/prompt", `{"text":"go","model":{"provider_id":"fake","model_id":"m"}}`); rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	<-g.started
	defer close(g.release)
	if rec := e.do("POST", base+"/shell", `{"command":"echo hi"}`); rec.Code != 409 {
		t.Fatalf("busy: %d %s", rec.Code, rec.Body)
	}
}
