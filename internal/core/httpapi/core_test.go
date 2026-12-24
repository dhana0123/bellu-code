package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

type env struct {
	t    *testing.T
	mux  *http.ServeMux
	bus  *event.Bus
	dir  string
	core *Core
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	db, err := session.Open(context.Background(), filepath.Join(dir, "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1',?,'p',1)`, dir); err != nil {
		t.Fatal(err)
	}
	bus := event.New()
	reg := provider.NewRegistry()
	if err := reg.Register(fake.New(fake.Turn{Parts: []provider.Part{
		provider.TextDelta{Text: "hello"},
	}})); err != nil {
		t.Fatal(err)
	}
	res, err := config.Load(config.Options{Project: dir, Home: dir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	snap := config.NewSnapshot(res)
	opts := config.Options{Project: dir, Home: dir, Getenv: func(string) string { return "" }}
	wt := config.NewWatcher(opts, snap, bus)
	c := NewCore(Deps{
		Store: session.NewStore(db, bus), Bus: bus, Providers: reg, Config: snap,
		Permissions: permission.New(bus, nil), Credentials: credential.Open(filepath.Join(dir, "cred")),
		ProjectID: "prj_1", ProjectDir: dir, Home: dir, Version: "1.2.3", Reload: wt.Reload,
	})
	mux := http.NewServeMux()
	if err := c.MountCore(mux, nil); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, mux: mux, bus: bus, dir: dir, core: c}
}

func (e *env) do(method, target, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, httptest.NewRequest(method, target, strings.NewReader(body)))
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func TestSessionLifecycle(t *testing.T) {
	e := newEnv(t)
	rec := e.do("POST", "/api/session", `{"title":"  first  "}`)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	s := decode[SessionInfo](t, rec)
	if s.Title != "first" || s.ProjectID != "prj_1" || s.Busy {
		t.Fatalf("session = %+v", s)
	}
	if rec = e.do("PATCH", "/api/session/"+s.ID, `{"title":"   "}`); rec.Code != 400 {
		t.Fatalf("blank title: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("PATCH", "/api/session/"+s.ID, `{"title":"`+strings.Repeat("x", 257)+`"}`); rec.Code != 400 {
		t.Fatalf("long title: %d", rec.Code)
	}
	if rec = e.do("PATCH", "/api/session/"+s.ID, `{"title":"renamed"}`); rec.Code != 200 {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	rec = e.do("POST", "/api/session/"+s.ID+"/fork", `{}`)
	if rec.Code != 201 || decode[SessionInfo](t, rec).ID == s.ID {
		t.Fatalf("fork: %d %s", rec.Code, rec.Body)
	}
	if got := decode[DataList[SessionInfo]](t, e.do("GET", "/api/session", "")); len(got.Data) != 2 {
		t.Fatalf("list = %d", len(got.Data))
	}
	if rec = e.do("DELETE", "/api/session/"+s.ID, ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec = e.do("GET", "/api/session/"+s.ID, ""); rec.Code != 404 {
		t.Fatalf("get after delete: %d", rec.Code)
	}
	eb := decode[ErrorBody](t, rec)
	if eb.Error.Code != CodeNotFound {
		t.Fatalf("code = %q", eb.Error.Code)
	}
}

func TestPromptRunsTurn(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	rec := e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"hi","model":{"provider_id":"fake","model_id":"m"}}`)
	if rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	acc := decode[PromptAccepted](t, rec)
	if acc.MessageID == "" || acc.TurnID == "" {
		t.Fatalf("accepted = %+v", acc)
	}
	rn, _ := e.core.existingRunner(s.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	msgs := decode[DataList[session.MessageWithParts]](t, e.do("GET", "/api/session/"+s.ID+"/message", ""))
	if len(msgs.Data) != 2 || msgs.Data[0].Message.Role != session.RoleUser || msgs.Data[1].Message.Outcome != session.OutcomeCompleted {
		t.Fatalf("messages = %+v", msgs.Data)
	}
	if rec = e.do("POST", "/api/session/ses_missing/prompt", `{"text":"hi"}`); rec.Code != 404 {
		t.Fatalf("missing session: %d", rec.Code)
	}
	// The first prompt stored fake/m on the session (a model switch), so a
	// prompt without a model runs on it.
	if got := decode[SessionInfo](t, e.do("GET", "/api/session/"+s.ID, "")); got.Model == nil || got.Model.ProviderID != "fake" {
		t.Fatalf("session model = %+v", got.Model)
	}
	if rec = e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"hi"}`); rec.Code != 202 {
		t.Fatalf("prompt without model: %d %s", rec.Code, rec.Body)
	}
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if rec = e.do("POST", "/api/session/"+s.ID+"/interrupt", ""); rec.Code != 204 {
		t.Fatalf("interrupt: %d", rec.Code)
	}
}

func TestPromptNeedsCredentials(t *testing.T) {
	e := newEnv(t)
	if err := e.core.d.Providers.Register(&needsKey{}); err != nil {
		t.Fatal(err)
	}
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	rec := e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"hi","model":{"provider_id":"keyed","model_id":"m"}}`)
	if rec.Code != 409 || decode[ErrorBody](t, rec).Error.Code != CodeUnauthenticatedProvider {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	if msgs := decode[DataList[session.MessageWithParts]](t, e.do("GET", "/api/session/"+s.ID+"/message", "")); len(msgs.Data) != 0 {
		t.Fatalf("history changed: %+v", msgs.Data)
	}
}

func TestPromptWithoutUsableModelFailsTurn(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	if s.Model != nil {
		t.Fatalf("a session created without a model stores none: %+v", s.Model)
	}
	// The test catalog is empty, so no Default_Model exists.
	if rec := e.do("GET", "/api/model/default", ""); rec.Code != 404 ||
		decode[ErrorBody](t, rec).Error.Fields[0].Reason != "no_usable_provider" {
		t.Fatalf("default: %d %s", rec.Code, rec.Body)
	}
	rec := e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"hi"}`)
	if rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	rn, _ := e.core.existingRunner(s.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	var kind string
	for _, ev := range e.bus.Snapshot() {
		if ev.Type != "session.error" {
			continue
		}
		var d struct {
			Error struct {
				Kind string `json:"kind"`
			} `json:"error"`
		}
		_ = json.Unmarshal(ev.Data, &d)
		kind = d.Error.Kind
	}
	if kind != "no_model" {
		t.Fatalf("session.error kind = %q", kind)
	}
}

func TestModelDefaultUsesConfigModel(t *testing.T) {
	e := newEnv(t)
	cfgFile := filepath.Join(e.dir, ".bellu", "bellu.jsonc")
	if err := os.MkdirAll(filepath.Dir(cfgFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgFile, []byte(`{"model":"fake/m"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.core.d.Reload(); err != nil {
		t.Fatal(err)
	}
	rec := e.do("GET", "/api/model/default", "")
	if rec.Code != 200 {
		t.Fatalf("default: %d %s", rec.Code, rec.Body)
	}
	if got := decode[DefaultModel](t, rec); got.ProviderID != "fake" || got.ModelID != "m" || got.Source != "config" {
		t.Fatalf("default = %+v", got)
	}
}

type needsKey struct{ fake.Provider }

func (*needsKey) ID() string             { return "keyed" }
func (*needsKey) NeedsCredentials() bool { return true }

func TestCredentialsNeverLeak(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("PUT", "/api/credential/fake", `{"key":"sk-secret-value"}`); rec.Code != 204 {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	rec := e.do("GET", "/api/provider", "")
	if strings.Contains(rec.Body.String(), "sk-secret") {
		t.Fatalf("leak: %s", rec.Body)
	}
	var has bool
	for _, p := range decode[DataList[ProviderEntry]](t, rec).Data {
		if p.ID == "fake" {
			has = p.HasCredentials
		}
	}
	if !has {
		t.Fatal("fake should have credentials")
	}
	if rec = e.do("DELETE", "/api/credential/fake", ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec = e.do("PUT", "/api/credential/nope", `{"key":"k"}`); rec.Code != 404 {
		t.Fatalf("unknown provider: %d", rec.Code)
	}
	if rec = e.do("PUT", "/api/credential/fake", `{"type":"bogus"}`); rec.Code != 400 {
		t.Fatalf("bad type: %d", rec.Code)
	}
}

func TestPermissionReplyErrors(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("POST", "/api/session/ses_x/permission/per_x/reply", `{"reply":"allow-once"}`); rec.Code != 404 {
		t.Fatalf("unknown id: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/session/ses_x/permission/per_x/reply", `{"reply":"maybe"}`); rec.Code != 400 {
		t.Fatalf("bad reply: %d %s", rec.Code, rec.Body)
	}
	if got := decode[DataList[permission.Request]](t, e.do("GET", "/api/permission/request", "")); len(got.Data) != 0 {
		t.Fatalf("pending = %v", got.Data)
	}
}

func TestConfigPatchWritesAndReloads(t *testing.T) {
	e := newEnv(t)
	rec := e.do("PATCH", "/api/config", `{"username":"ada","server":{"password":"pw"}}`)
	if rec.Code != 200 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), `"pw"`) {
		t.Fatalf("password leaked: %s", rec.Body)
	}
	if got := decode[config.Config](t, rec); got.Username != "ada" {
		t.Fatalf("username = %q", got.Username)
	}
	data, err := os.ReadFile(filepath.Join(e.dir, ".bellu", "bellu.jsonc"))
	if err != nil || !strings.Contains(string(data), "ada") {
		t.Fatalf("file = %q, %v", data, err)
	}
	before := string(data)
	if rec = e.do("PATCH", "/api/config", `{"update":"sometimes"}`); rec.Code != 400 {
		t.Fatalf("bad value: %d %s", rec.Code, rec.Body)
	}
	if data, _ = os.ReadFile(filepath.Join(e.dir, ".bellu", "bellu.jsonc")); string(data) != before {
		t.Fatalf("file changed after rejected patch: %q", data)
	}
}

func TestReadOnlyRoutes(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/api/model", "/api/agent", "/api/mcp", "/api/skill", "/api/provider", "/api/config"} {
		if rec := e.do("GET", p, ""); rec.Code != 200 {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}
	agents := decode[DataList[AgentEntry]](t, e.do("GET", "/api/agent", ""))
	names := map[string]bool{}
	labels := map[string]string{}
	for _, a := range agents.Data {
		names[a.Name] = true
		labels[a.Name] = a.Label
	}
	if names["secure"] || labels["build"] != "Secure Build" || labels["plan"] != "Secure Plan" {
		t.Fatalf("labels = %v, agents = %+v", labels, agents.Data)
	}
	if !names["build"] || !names["plan"] {
		t.Fatalf("agents = %+v", agents.Data)
	}
	if rec := e.do("GET", "/api/model?bogus=1", ""); rec.Code != 400 {
		t.Fatalf("unknown query: %d", rec.Code)
	}
}

func TestInfoLinks(t *testing.T) {
	e := newEnv(t)
	info := decode[Info](t, e.do("GET", "/api/info", ""))
	if info.Version != "1.2.3" || info.Links.Console != "" || len(info.Notices) != 2 {
		t.Fatalf("info = %+v", info)
	}
	if rec := e.do("PATCH", "/api/config", `{"endpoints":{"console":"https://console.example.test"}}`); rec.Code != 200 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	info = decode[Info](t, e.do("GET", "/api/info", ""))
	if info.Links.Console != "https://console.example.test" || len(info.Notices) != 1 {
		t.Fatalf("info = %+v", info)
	}
}

func TestEventStreamSendsConnected(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("GET", "/api/event", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { e.mux.ServeHTTP(rec, req); close(done) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-done
	if !strings.Contains(rec.Body.String(), "event: server.connected") {
		t.Fatalf("body = %q", rec.Body)
	}
}

// A key read from an environment variable is reported as a flag only.
func TestEnvKeyNeverInProviderList(t *testing.T) {
	e := newEnv(t)
	e.core.d.Credentials.SetEnv(func(id string) []string {
		if id == "fake" {
			return []string{"CATALOG_FAKE_KEY"}
		}
		return nil
	}, func(k string) string {
		if k == "CATALOG_FAKE_KEY" {
			return "sk-env-secret-value"
		}
		return ""
	})
	rec := e.do("GET", "/api/provider", "")
	if strings.Contains(rec.Body.String(), "sk-env-secret-value") {
		t.Fatalf("leak: %s", rec.Body)
	}
	var has bool
	for _, p := range decode[DataList[ProviderEntry]](t, rec).Data {
		if p.ID == "fake" {
			has = p.HasCredentials
		}
	}
	if !has {
		t.Fatal("fake should have credentials from the environment")
	}
}
