package httpapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// effortEnv is refsEnv with a catalog where fake/m is reasoning capable and
// fake/plain is not.
func effortEnv(t *testing.T) *env {
	e := refsEnv(t)
	models := []catalog.Model{
		{ProviderID: "fake", ID: "m", Name: "M", Capabilities: catalog.Capabilities{Tools: true, Reasoning: true}},
		{ProviderID: "fake", ID: "plain", Name: "Plain", Capabilities: catalog.Capabilities{Tools: true}},
	}
	e.core.d.Models = modelpick.New(modelpick.Inputs{Config: e.core.cfg, Providers: e.core.d.Providers,
		Credentials: e.core.d.Credentials, Models: func(config.Config) []catalog.Model { return models }})
	if e.core.resolver() != e.core.d.Models {
		t.Fatal("resolver built before the test catalog was set")
	}
	return e
}

func (e *env) fakeProvider() *fake.Provider {
	e.t.Helper()
	p, found := e.core.d.Providers.Get("fake")
	if !found {
		e.t.Fatal("fake provider not registered")
	}
	return p.(*fake.Provider)
}

// lastEffort is the reasoning effort of the newest provider request.
func (e *env) lastEffort() provider.Effort {
	e.t.Helper()
	reqs := e.fakeProvider().Requests()
	if len(reqs) == 0 {
		e.t.Fatal("no provider request")
	}
	return reqs[len(reqs)-1].Reasoning
}

func (e *env) sessionOn(model string) string {
	e.t.Helper()
	return decode[SessionInfo](e.t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"`+model+`"}}`)).ID
}

// storedEffort returns the effort of the Inbox item and of its user message.
func (e *env) storedEffort(sid string, acc PromptAccepted) (inbox, message string) {
	e.t.Helper()
	ctx := context.Background()
	it, err := e.core.d.Store.GetInbox(ctx, acc.InboxID)
	if err != nil {
		e.t.Fatalf("inbox: %v", err)
	}
	msgs, err := e.core.d.Store.Messages(ctx, sid)
	if err != nil {
		e.t.Fatalf("messages: %v", err)
	}
	for _, m := range msgs {
		if m.Message.ID == acc.MessageID {
			return it.ReasoningEffort, m.Message.ReasoningEffort
		}
	}
	e.t.Fatalf("message %s not found", acc.MessageID)
	return "", ""
}

func effortField(v string) string {
	b, _ := json.Marshal(v)
	return `"reasoning_effort":` + string(b)
}

func TestPromptEffortInvalidIs400AndStoresNothing(t *testing.T) {
	e := effortEnv(t)
	writeCommand(t, e.dir, "ship", "Ship $ARGUMENTS")
	for _, v := range []string{"", "HIGH", "Medium", "ultra", " low", "XHigh"} {
		for route, body := range map[string]string{
			"prompt":  `{"text":"hi",` + effortField(v) + `}`,
			"skill":   `{"name":"alpha",` + effortField(v) + `}`,
			"command": `{"name":"ship",` + effortField(v) + `}`,
		} {
			sid := e.sessionOn("m")
			rec := e.do("POST", "/api/session/"+sid+"/"+route, body)
			if rec.Code != 400 {
				t.Fatalf("%s %q: %d %s", route, v, rec.Code, rec.Body)
			}
			eb := decode[ErrorBody](t, rec)
			if len(eb.Error.Fields) != 1 || eb.Error.Fields[0].Path != "body.reasoning_effort" ||
				!strings.Contains(eb.Error.Message, "off, none, minimal, low, medium, high, xhigh, max") {
				t.Fatalf("%s %q: error = %+v", route, v, eb.Error)
			}
			e.storedNothing(t, sid)
		}
	}
	// A rejected prompt with a model switch leaves the session model as it was.
	sid := e.sessionOn("m")
	rec := e.do("POST", "/api/session/"+sid+"/prompt",
		`{"text":"hi","model":{"provider_id":"fake","model_id":"plain"},"reasoning_effort":"ultra"}`)
	if rec.Code != 400 {
		t.Fatalf("switch + invalid: %d %s", rec.Code, rec.Body)
	}
	sess, err := e.core.d.Store.GetSession(context.Background(), sid)
	if err != nil || sess.Model == nil || sess.Model.ModelID != "m" {
		t.Fatalf("session model = %+v (%v)", sess.Model, err)
	}
	e.storedNothing(t, sid)
}

func TestPromptEffortReachesInboxMessageAndRequest(t *testing.T) {
	e := effortEnv(t)
	writeCommand(t, e.dir, "ship", "Ship $ARGUMENTS")
	cases := []struct {
		route, body string
		stored      string
		sent        provider.Effort
	}{
		{"prompt", `{"text":"hi","reasoning_effort":"high"}`, "high", provider.EffortHigh},
		{"prompt", `{"text":"hi","reasoning_effort":"off"}`, "off", provider.EffortOff},
		{"skill", `{"name":"alpha","reasoning_effort":"low"}`, "low", provider.EffortLow},
		{"command", `{"name":"ship","reasoning_effort":"high"}`, "high", provider.EffortHigh},
	}
	for _, c := range cases {
		sid := e.sessionOn("m")
		rec := e.do("POST", "/api/session/"+sid+"/"+c.route, c.body)
		if rec.Code != 202 {
			t.Fatalf("%s: %d %s", c.body, rec.Code, rec.Body)
		}
		acc := decode[PromptAccepted](t, rec)
		e.waitIdle(sid)
		inbox, msg := e.storedEffort(sid, acc)
		if inbox != c.stored || msg != c.stored {
			t.Fatalf("%s: inbox %q message %q, want %q", c.body, inbox, msg, c.stored)
		}
		if got := e.lastEffort(); got != c.sent {
			t.Fatalf("%s: request effort %q, want %q", c.body, got, c.sent)
		}
	}
}

func TestPromptEffortOmittedDefaults(t *testing.T) {
	e := effortEnv(t)
	cases := []struct {
		name, session, body, want string
	}{
		{"capable omitted", "m", `{"text":"hi"}`, "medium"},
		{"not capable omitted", "plain", `{"text":"hi"}`, ""},
		{"not capable given", "plain", `{"text":"hi","reasoning_effort":"high"}`, ""},
		// The capability check uses the model switched to in the same request.
		{"switch to capable", "plain", `{"text":"hi","model":{"provider_id":"fake","model_id":"m"}}`, "medium"},
		{"switch to plain", "m", `{"text":"hi","model":{"provider_id":"fake","model_id":"plain"},"reasoning_effort":"low"}`, ""},
	}
	for _, c := range cases {
		sid := e.sessionOn(c.session)
		rec := e.do("POST", "/api/session/"+sid+"/prompt", c.body)
		if rec.Code != 202 {
			t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		acc := decode[PromptAccepted](t, rec)
		e.waitIdle(sid)
		inbox, msg := e.storedEffort(sid, acc)
		if inbox != c.want || msg != c.want {
			t.Fatalf("%s: inbox %q message %q, want %q", c.name, inbox, msg, c.want)
		}
		if got := e.lastEffort(); string(got) != c.want {
			t.Fatalf("%s: request effort %q, want %q", c.name, got, c.want)
		}
	}
}

// newestInbox returns the newest Inbox item of the session and its message.
func (e *env) newestInbox(sid string) (session.InboxItem, session.Message) {
	e.t.Helper()
	ctx := context.Background()
	msgs, err := e.core.d.Store.Messages(ctx, sid)
	if err != nil {
		e.t.Fatal(err)
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i].Message
		if m.Role != session.RoleUser {
			continue
		}
		db, err := session.Open(ctx, filepath.Join(e.dir, "bellu.db"))
		if err != nil {
			e.t.Fatal(err)
		}
		defer db.Close()
		var id string
		if err := db.QueryRowContext(ctx, `SELECT id FROM session_inbox WHERE message_id = ?`, m.ID).Scan(&id); err != nil {
			e.t.Fatalf("inbox of message %s: %v", m.ID, err)
		}
		it, err := e.core.d.Store.GetInbox(ctx, id)
		if err != nil {
			e.t.Fatal(err)
		}
		return it, m
	}
	e.t.Fatal("no user message")
	return session.InboxItem{}, session.Message{}
}

func TestScheduleAndNotifyReuseRecordedEffort(t *testing.T) {
	ctx := context.Background()
	e := effortEnv(t)
	sid := e.sessionOn("m")
	if rec := e.do("POST", "/api/session/"+sid+"/prompt", `{"text":"hi","reasoning_effort":"low"}`); rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	e.waitIdle(sid)

	if err := e.core.FireSchedule(ctx, session.Schedule{SessionID: sid, Prompt: "scheduled"}); err != nil {
		t.Fatal(err)
	}
	e.waitIdle(sid)
	it, msg := e.newestInbox(sid)
	if it.Text != "scheduled" || it.ReasoningEffort != "low" || msg.ReasoningEffort != "low" {
		t.Fatalf("scheduled: inbox %+v message effort %q", it, msg.ReasoningEffort)
	}
	if got := e.lastEffort(); got != provider.EffortLow {
		t.Fatalf("scheduled request effort %q", got)
	}

	notice := session.Notice{Source: "subagent", State: "completed", SessionID: "ses_child"}
	if err := e.core.Notify(ctx, sid, "child done", notice); err != nil {
		t.Fatal(err)
	}
	e.waitIdle(sid)
	it, msg = e.newestInbox(sid)
	if it.Text != "child done" || it.ReasoningEffort != "low" || it.Notice == nil || *it.Notice != notice {
		t.Fatalf("notify inbox = %+v", it)
	}
	if !msg.Synthetic || msg.Notice == nil || *msg.Notice != notice {
		t.Fatalf("notify message = %+v", msg)
	}
	if got := e.lastEffort(); got != provider.EffortLow {
		t.Fatalf("notify request effort %q", got)
	}

	// With no effort recorded the runner resolves it: medium on a capable model.
	fresh := e.sessionOn("m")
	if err := e.core.FireSchedule(ctx, session.Schedule{SessionID: fresh, Prompt: "first"}); err != nil {
		t.Fatal(err)
	}
	e.waitIdle(fresh)
	if got := e.lastEffort(); got != provider.EffortMedium {
		t.Fatalf("unrecorded schedule effort %q", got)
	}
}

func TestResumeAndRecoverReuseRecordedEffort(t *testing.T) {
	ctx := context.Background()
	e := effortEnv(t)
	e.core.d.Runner.Instance = "ins_me"
	sid := e.sessionOn("m")
	if rec := e.do("POST", "/api/session/"+sid+"/prompt", `{"text":"hi","reasoning_effort":"high"}`); rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	e.waitIdle(sid)

	before := len(e.fakeProvider().Requests())
	if rec := e.do("POST", "/api/session/"+sid+"/resume", `{}`); rec.Code != 202 {
		t.Fatalf("resume: %d %s", rec.Code, rec.Body)
	}
	e.waitIdle(sid)
	if len(e.fakeProvider().Requests()) == before {
		t.Fatal("resume sent no request")
	}
	if got := e.lastEffort(); got != provider.EffortHigh {
		t.Fatalf("resume effort %q", got)
	}

	// Another process holds the claim and dies; Recover resumes the turn.
	st := e.core.d.Store
	if err := st.ClaimSession(ctx, session.Claim{SessionID: sid, Instance: "ins_other"}); err != nil {
		t.Fatal(err)
	}
	db, err := session.Open(ctx, filepath.Join(e.dir, "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := time.Now().Add(-session.ClaimStale - time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE session_claim SET heartbeat = ? WHERE session_id = ?`, old, sid); err != nil {
		t.Fatal(err)
	}
	before = len(e.fakeProvider().Requests())
	res, err := e.core.Recover(ctx)
	if err != nil || len(res) != 1 || res[0].Err != nil || res[0].Failed {
		t.Fatalf("recover = %+v %v", res, err)
	}
	e.waitIdle(sid)
	if len(e.fakeProvider().Requests()) == before {
		t.Fatal("recover sent no request")
	}
	if got := e.lastEffort(); got != provider.EffortHigh {
		t.Fatalf("recover effort %q", got)
	}
}
