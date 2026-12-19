package httpapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"pgregory.net/rapid"
)

// Feature: skills-mcp-context-composer-parity, Property 7: Skill activation composes the user message from the skill body and arguments
// **Validates: Requirements 4.1, 4.2**
func TestProperty7SkillActivationMessage(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		body := rapid.StringMatching(`[A-Za-z0-9 .,\n]{1,60}`).Draw(rt, "body")
		args := rapid.StringMatching(`[A-Za-z0-9 .,]{0,30}`).Draw(rt, "args")
		msg := composeSkillMessage(body, args)
		i := strings.Index(msg, body)
		if i < 0 {
			rt.Fatalf("message %q lacks body %q", msg, body)
		}
		if a := strings.TrimSpace(args); a != "" {
			if !strings.Contains(msg[i+len(body):], args) {
				rt.Fatalf("arguments %q not after the body in %q", args, msg)
			}
		}
	})
}

const modelJSON = `"model":{"provider_id":"fake","model_id":"m"}`

func (e *env) sessionWithModel() string {
	e.t.Helper()
	rec := e.do("POST", "/api/session", `{`+modelJSON+`}`)
	return decode[SessionInfo](e.t, rec).ID
}

func TestSessionSkillComposesAndAccepts(t *testing.T) {
	e := refsEnv(t)
	sid := e.sessionWithModel()
	rec := e.do("POST", "/api/session/"+sid+"/skill", `{"name":"alpha","arguments":"extra words"}`)
	if rec.Code != 202 {
		t.Fatalf("skill: %d %s", rec.Code, rec.Body)
	}
	acc := decode[PromptAccepted](t, rec)
	if acc.InboxID == "" || acc.MessageID == "" || acc.TurnID == "" {
		t.Fatalf("accepted = %+v", acc)
	}
	e.waitIdle(sid)
	it, err := e.core.d.Store.GetInbox(context.Background(), acc.InboxID)
	if err != nil || it.Text != "ALPHA BODY\n\nextra words" {
		t.Fatalf("text = %q (%v)", it.Text, err)
	}
	// The same 202 shape as session.prompt.
	p := decode[map[string]any](t, e.do("POST", "/api/session/"+e.sessionWithModel()+"/prompt", `{"text":"x",`+modelJSON+`}`))
	s := decode[map[string]any](t, e.do("POST", "/api/session/"+e.sessionWithModel()+"/skill", `{"name":"beta"}`))
	if !reflect.DeepEqual(keys(p), keys(s)) {
		t.Fatalf("keys differ: %v vs %v", keys(p), keys(s))
	}
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestSessionSkillUnknownOrDisabledIs404(t *testing.T) {
	e := refsEnv(t)
	sid := e.sessionWithModel()
	if rec := e.do("POST", "/api/session/"+sid+"/skill", `{"name":"nope"}`); rec.Code != 404 {
		t.Fatalf("unknown: %d", rec.Code)
	}
	res := *e.core.d.Config.Current()
	res.Config.DisabledSkills = []string{"alpha"}
	e.core.d.Config.Store(&res)
	if rec := e.do("POST", "/api/session/"+sid+"/skill", `{"name":"alpha"}`); rec.Code != 404 {
		t.Fatalf("disabled: %d", rec.Code)
	}
	e.storedNothing(t, sid)
	if rec := e.do("POST", "/api/session/ses_none/skill", `{"name":"beta"}`); rec.Code != 404 {
		t.Fatalf("unknown session: %d", rec.Code)
	}
}

func writeCommand(t *testing.T, dir, name, text string) {
	t.Helper()
	d := filepath.Join(dir, ".bellu", "commands")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, name+".md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCommandListMergesSources(t *testing.T) {
	e := refsEnv(t)
	writeCommand(t, e.dir, "ship", "---\ndescription: ship it\n---\nShip $ARGUMENTS")
	writeCommand(t, e.dir, "alpha", "file wins over skill")
	rec := e.do("GET", "/api/command", "")
	if rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	src := map[string]string{}
	for _, c := range decode[DataList[CommandInfo]](t, rec).Data {
		src[c.Name] = c.Source
	}
	want := map[string]string{"review": "builtin", "init": "builtin", "schedule": "builtin", "ship": "file", "alpha": "file", "beta": "skill"}
	if !reflect.DeepEqual(src, want) {
		t.Fatalf("sources = %v, want %v", src, want)
	}
	if rec := e.do("GET", "/api/command?session=ses_none", ""); rec.Code != 404 {
		t.Fatalf("unknown session: %d", rec.Code)
	}
}

func TestSessionCommandUnknownIs404(t *testing.T) {
	e := refsEnv(t)
	sid := e.sessionWithModel()
	if rec := e.do("POST", "/api/session/"+sid+"/command", `{"name":"nope"}`); rec.Code != 404 {
		t.Fatalf("unknown: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/session/"+sid+"/command", `{"name":"srv:p"}`); rec.Code != 404 {
		t.Fatalf("mcp without server: %d", rec.Code)
	}
	e.storedNothing(t, sid)
}

func TestSessionCommandExpandsAndAppliesAgentModel(t *testing.T) {
	e := refsEnv(t)
	writeCommand(t, e.dir, "ship", "---\nagent: "+agent.Plan+"\nmodel: fake/m\n---\nShip $ARGUMENTS now")
	rec := e.do("POST", "/api/session", `{}`)
	sid := decode[SessionInfo](t, rec).ID
	rec = e.do("POST", "/api/session/"+sid+"/command", `{"name":"ship","arguments":"v2"}`)
	if rec.Code != 202 {
		t.Fatalf("command: %d %s", rec.Code, rec.Body)
	}
	acc := decode[PromptAccepted](t, rec)
	if acc.InboxID == "" || acc.MessageID == "" || acc.TurnID == "" {
		t.Fatalf("accepted = %+v", acc)
	}
	e.waitIdle(sid)
	it, err := e.core.d.Store.GetInbox(context.Background(), acc.InboxID)
	if err != nil || it.Text != "Ship v2 now" {
		t.Fatalf("text = %q (%v)", it.Text, err)
	}
	sess, err := e.core.d.Store.GetSession(context.Background(), sid)
	if err != nil || sess.Model == nil || sess.Model.ProviderID != "fake" || sess.Model.ModelID != "m" {
		t.Fatalf("session model = %+v (%v)", sess.Model, err)
	}
	msgs, err := e.core.d.Store.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range msgs {
		if m.Message.Agent == agent.Plan {
			found = true
		}
	}
	if !found {
		t.Fatalf("no message by agent %q", agent.Plan)
	}
}

func TestSessionCommandSkillEntryBehavesLikeSkill(t *testing.T) {
	e := refsEnv(t)
	sid := e.sessionWithModel()
	rec := e.do("POST", "/api/session/"+sid+"/command", `{"name":"beta","arguments":"more"}`)
	if rec.Code != 202 {
		t.Fatalf("command: %d %s", rec.Code, rec.Body)
	}
	e.waitIdle(sid)
	it, err := e.core.d.Store.GetInbox(context.Background(), decode[PromptAccepted](t, rec).InboxID)
	if err != nil || it.Text != "BETA BODY\n\nmore" {
		t.Fatalf("text = %q (%v)", it.Text, err)
	}
}

// mcpPromptEnv connects an in-memory MCP server with prompt "greet"; its
// prompts/get fails with a message holding a secret when failGet is set.
func mcpPromptEnv(t *testing.T, failGet bool) *env {
	e := refsEnv(t)
	m := mcp.New(mcp.Options{Transport: func(name string, _ config.MCPServer) (sdk.Transport, error) {
		srv := sdk.NewServer(&sdk.Implementation{Name: name, Version: "1"}, nil)
		srv.AddPrompt(&sdk.Prompt{Name: "greet", Description: "say hi", Arguments: []*sdk.PromptArgument{{Name: "who"}}},
			func(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
				if failGet {
					return nil, errors.New("Bearer sk-secret-token leaked")
				}
				return &sdk.GetPromptResult{Messages: []*sdk.PromptMessage{
					{Role: "user", Content: &sdk.TextContent{Text: "hello " + req.Params.Arguments["who"]}},
					{Role: "user", Content: &sdk.TextContent{Text: "second"}}}}, nil
			})
		ct, st := sdk.NewInMemoryTransports()
		ss, err := srv.Connect(context.Background(), st, nil)
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { ss.Close() })
		return ct, nil
	}})
	t.Cleanup(func() { m.Close() })
	m.Apply(map[string]config.MCPServer{"srv": {Type: "local", Command: []string{"unused"}}})
	m.Wait()
	e.core.d.MCP = m
	return e
}

func TestSessionCommandMCPPrompt(t *testing.T) {
	e := mcpPromptEnv(t, false)
	sid := e.sessionWithModel()
	var found bool
	for _, c := range decode[DataList[CommandInfo]](t, e.do("GET", "/api/command", "")).Data {
		if c.Name == "srv:greet" && c.Source == "mcp" && c.Hint == "<who>" {
			found = true
		}
	}
	if !found {
		t.Fatal("srv:greet missing from command.list")
	}
	rec := e.do("POST", "/api/session/"+sid+"/command", `{"name":"srv:greet","arguments":"bob"}`)
	if rec.Code != 202 {
		t.Fatalf("command: %d %s", rec.Code, rec.Body)
	}
	e.waitIdle(sid)
	it, err := e.core.d.Store.GetInbox(context.Background(), decode[PromptAccepted](t, rec).InboxID)
	if err != nil || it.Text != "hello bob\n\nsecond" {
		t.Fatalf("text = %q (%v)", it.Text, err)
	}
}

func TestSessionCommandMCPFailureIs502WithoutCredentials(t *testing.T) {
	e := mcpPromptEnv(t, true)
	sid := e.sessionWithModel()
	rec := e.do("POST", "/api/session/"+sid+"/command", `{"name":"srv:greet","arguments":"bob"}`)
	if rec.Code != 502 {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	if body := rec.Body.String(); strings.Contains(body, "sk-secret") || strings.Contains(body, "Bearer") || !strings.Contains(body, mcpPromptFailed) {
		t.Fatalf("body = %s", body)
	}
	e.storedNothing(t, sid)
}
