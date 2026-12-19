package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// seedTurn stores a user message and a completed assistant message.
func seedTurn(t testing.TB, e *env, sid, text string, in, out int64) {
	t.Helper()
	ctx := context.Background()
	st := e.core.d.Store
	u := session.Message{ID: session.NewMessageID(), SessionID: sid, Role: session.RoleUser}
	if err := st.AppendMessage(ctx, u); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]string{"text": text})
	if err := st.UpsertPart(ctx, session.Part{ID: session.NewPartID(), MessageID: u.ID, Type: session.PartText, Data: data}); err != nil {
		t.Fatal(err)
	}
	a := session.Message{ID: session.NewMessageID(), SessionID: sid, Role: session.RoleAssistant,
		Outcome: session.OutcomeCompleted, TokensInput: &in, TokensOutput: &out}
	if err := st.AppendMessage(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertPart(ctx, session.Part{ID: session.NewPartID(), MessageID: a.ID, Type: session.PartText, Data: json.RawMessage(`{"text":"reply"}`)}); err != nil {
		t.Fatal(err)
	}
}

func newStatsSession(t testing.TB, e *env) string {
	t.Helper()
	rec := e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	return decode[SessionInfo](t.(*testing.T), rec).ID
}

func TestSessionStatsRoute(t *testing.T) {
	e := newEnv(t)
	sid := newStatsSession(t, e)
	seedTurn(t, e, sid, "hello", 10, 4)
	seedTurn(t, e, sid, "again", 5, 1)
	rec := e.do("GET", "/api/session/"+sid+"/stats", "")
	if rec.Code != 200 {
		t.Fatalf("stats: %d %s", rec.Code, rec.Body)
	}
	got := decode[SessionStatsResponse](t, rec)
	if got.Input != 15 || got.Output != 5 || got.UserMessages != 2 || got.AssistantMessages != 2 {
		t.Fatalf("stats = %+v", got)
	}
	if got.Model != "fake/m" || got.Provider != "fake" {
		t.Fatalf("model = %q provider = %q", got.Model, got.Provider)
	}
	if rec := e.do("GET", "/api/session/ses_missing/stats", ""); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
}

func TestSessionSystemRoute(t *testing.T) {
	e := newEnv(t)
	sid := newStatsSession(t, e)
	rec := e.do("GET", "/api/session/"+sid+"/system", "")
	if rec.Code != 200 {
		t.Fatalf("system: %d %s", rec.Code, rec.Body)
	}
	got := decode[SessionSystem](t, rec)
	if len(got.Blocks) == 0 || got.Blocks[0] == "" {
		t.Fatalf("blocks = %q", got.Blocks)
	}
	if rec := e.do("GET", "/api/session/ses_missing/system", ""); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
}

func TestSessionModelMessagesRoute(t *testing.T) {
	e := newEnv(t)
	sid := newStatsSession(t, e)
	seedTurn(t, e, sid, "hello", 1, 1)
	rec := e.do("GET", "/api/session/"+sid+"/model-messages", "")
	if rec.Code != 200 {
		t.Fatalf("model messages: %d %s", rec.Code, rec.Body)
	}
	got := decode[SessionModelMessages](t, rec)
	if len(got.Messages) != 2 || got.Messages[0].Role != "user" || got.Messages[0].Text != "hello" ||
		got.Messages[1].Role != "assistant" || got.Messages[1].Text != "reply" {
		t.Fatalf("messages = %+v", got.Messages)
	}
	if rec := e.do("GET", "/api/session/ses_missing/model-messages", ""); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
}

// Feature: skills-mcp-context-composer-parity, Property 27: Secrets never reach export, system or model-message output
//
// **Validates: Requirements 16.4, 16.5, 10.8**
func TestProperty27_SecretsNeverReachSessionOutputs(t *testing.T) {
	prevWait := ConfigReloadWait
	ConfigReloadWait = 50 * time.Millisecond // the watcher is not running here
	t.Cleanup(func() { ConfigReloadWait = prevWait })
	e := newEnv(t)
	sid := newStatsSession(t, e)
	seedTurn(t, e, sid, "hello", 1, 1)
	rapid.Check(t, func(rt *rapid.T) {
		key := secretValue("key").Draw(rt, "key")
		access := secretValue("access").Draw(rt, "access")
		refresh := secretValue("refresh").Draw(rt, "refresh")
		opt := secretValue("opt").Draw(rt, "opt")
		header := secretValue("hdr").Draw(rt, "hdr")
		secrets := []string{key, access, refresh, opt, header}
		body := fmt.Sprintf(`{"key":%q}`, key)
		if rapid.Bool().Draw(rt, "oauth") {
			body = fmt.Sprintf(`{"type":"oauth","access":%q,"refresh":%q,"expires":1}`, access, refresh)
		}
		if rec := e.do("PUT", "/api/credential/fake", body); rec.Code != 204 {
			rt.Fatalf("credential: %d %s", rec.Code, rec.Body)
		}
		patch := fmt.Sprintf(`{"providers":{"fake":{"options":{"api_key":%q},"headers":{"X-Auth":%q}}}}`, opt, header)
		if rec := e.do("PATCH", "/api/config", patch); rec.Code != 200 {
			rt.Fatalf("config: %d %s", rec.Code, rec.Body)
		}
		for _, route := range []string{"system", "model-messages", "stats", "export"} {
			rec := e.do("GET", "/api/session/"+sid+"/"+route, "")
			if rec.Code != 200 {
				rt.Fatalf("%s: %d %s", route, rec.Code, rec.Body)
			}
			if leaks := secretLeaks(surfaceOf(rec), secrets...); len(leaks) > 0 {
				rt.Fatalf("%s leaks %v", route, leaks)
			}
		}
	})
}

func surfaceOf(rec *httptest.ResponseRecorder) string {
	var b strings.Builder
	b.WriteString(rec.Body.String())
	for k, v := range rec.Header() {
		b.WriteString(k + ": " + strings.Join(v, ",") + "\n")
	}
	return b.String()
}

// Feature: skills-mcp-context-composer-parity, Property 26: Export reproduces message.list data exactly
//
// **Validates: Requirements 16.3**
func TestProperty26_ExportReproducesMessageList(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		sid := newStatsSession(t, e)
		n := rapid.IntRange(0, 4).Draw(rt, "turns")
		for i := 0; i < n; i++ {
			seedTurn(t, e, sid, rapid.StringMatching(`[a-z ]{0,20}`).Draw(rt, "text"), int64(i+1), 1)
		}
		if n > 0 && rapid.Bool().Draw(rt, "revert") {
			msgs, err := e.core.d.Store.Messages(context.Background(), sid)
			if err != nil {
				rt.Fatal(err)
			}
			body := fmt.Sprintf(`{"message_id":%q}`, msgs[rapid.IntRange(0, len(msgs)-1).Draw(rt, "at")].Message.ID)
			e.do("POST", "/api/session/"+sid+"/revert", body) // staging is best effort; export must match either way
		}
		lrec := e.do("GET", "/api/session/"+sid+"/message?include_reverted=true", "")
		erec := e.do("GET", "/api/session/"+sid+"/export", "")
		if lrec.Code != 200 || erec.Code != 200 {
			rt.Fatalf("list %d export %d", lrec.Code, erec.Code)
		}
		var list struct {
			Data []json.RawMessage `json:"data"`
		}
		var exp struct {
			Version  int               `json:"version"`
			Messages []json.RawMessage `json:"messages"`
		}
		if err := json.Unmarshal(lrec.Body.Bytes(), &list); err != nil {
			rt.Fatal(err)
		}
		if err := json.Unmarshal(erec.Body.Bytes(), &exp); err != nil {
			rt.Fatal(err)
		}
		if exp.Version != 1 || len(exp.Messages) != len(list.Data) {
			rt.Fatalf("version %d, %d messages vs %d", exp.Version, len(exp.Messages), len(list.Data))
		}
		for i := range list.Data {
			var a, b any
			_ = json.Unmarshal(list.Data[i], &a)
			_ = json.Unmarshal(exp.Messages[i], &b)
			if !reflect.DeepEqual(a, b) {
				rt.Fatalf("message %d differs:\n%s\n%s", i, list.Data[i], exp.Messages[i])
			}
		}
	})
}

func TestSessionExportMissing(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("GET", "/api/session/ses_missing/export", ""); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
}

func TestSessionInfoDirectoryMissing(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	if s.DirectoryMissing {
		t.Fatal("project folder exists but directory_missing is true")
	}
	gone := t.TempDir() + "/gone"
	if _, err := e.core.d.Store.SetSessionDirectory(context.Background(), s.ID, gone); err != nil {
		t.Fatal(err)
	}
	got := decode[SessionInfo](t, e.do("GET", "/api/session/"+s.ID, ""))
	if !got.DirectoryMissing {
		t.Fatal("missing folder: directory_missing is false")
	}
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	got = decode[SessionInfo](t, e.do("GET", "/api/session/"+s.ID, ""))
	if got.DirectoryMissing {
		t.Fatal("existing folder: directory_missing is true")
	}
}
