package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/setup"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

const (
	svhToken = "svh-api-token"
	svhKey   = "sk-svh-secret-key-123"
)

// svhFailStore wraps a setup.Store and fails Finish on demand.
type svhFailStore struct {
	setup.Store
	mu      sync.Mutex
	failFin bool
}

func (s *svhFailStore) Finish(ctx context.Context) (session.SetupState, error) {
	s.mu.Lock()
	f := s.failFin
	s.mu.Unlock()
	if f {
		return session.SetupState{}, errors.New("disk full")
	}
	return s.Store.Finish(ctx)
}

type svhKeys struct {
	mu  sync.Mutex
	key config.Secret
	ok  bool
}

func (k *svhKeys) Get(context.Context) (config.Secret, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.key, k.ok, nil
}
func (k *svhKeys) Put(_ context.Context, s config.Secret) error {
	k.mu.Lock()
	k.key, k.ok = s, true
	k.mu.Unlock()
	return nil
}
func (k *svhKeys) Delete(context.Context) error {
	k.mu.Lock()
	k.key, k.ok = "", false
	k.mu.Unlock()
	return nil
}

type svhURLs struct {
	mu   sync.Mutex
	url  string
	ok   bool
	fail bool
}

func (u *svhURLs) Get(context.Context) (string, bool, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.url, u.ok, nil
}
func (u *svhURLs) Set(_ context.Context, s string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.fail {
		return errors.New("config write failed")
	}
	u.url, u.ok = s, true
	return nil
}
func (u *svhURLs) Clear(context.Context) error {
	u.mu.Lock()
	u.url, u.ok = "", false
	u.mu.Unlock()
	return nil
}

type svhEnv struct {
	t         *testing.T
	srv       *httptest.Server
	dbPath    string
	providers int
	store     *svhFailStore
	urls      *svhURLs
	keys      *svhKeys
	graph     *httptest.Server
	graphBody func(w http.ResponseWriter, r *http.Request)
}

func svhNew(t *testing.T) *svhEnv {
	t.Helper()
	e := &svhEnv{t: t, dbPath: filepath.Join(t.TempDir(), "bellu.db"), urls: &svhURLs{}, keys: &svhKeys{}}
	e.graphBody = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+svhKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"graph":{"version":"1"},"items":[],"nextCursor":""}`))
	}
	e.graph = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { e.graphBody(w, r) }))
	t.Cleanup(e.graph.Close)
	e.start()
	return e
}

// start (re)opens the DB and serves a fresh Core; it models a restart.
func (e *svhEnv) start() {
	t := e.t
	t.Helper()
	if e.srv != nil {
		e.srv.Close()
	}
	db, err := session.Open(context.Background(), e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	bus := event.New()
	st := session.NewStore(db, bus)
	e.store = &svhFailStore{Store: st}
	svc := &setup.Service{
		Store:              e.store,
		ProvidersConnected: func(context.Context) (int, error) { return e.providers, nil },
		ProjectCount:       func(context.Context) (int, error) { return 0, nil },
		Intel:              func(context.Context) (string, string) { return "", "" },
		OwnGraphConfigured: func(context.Context) bool { return false },
		Source:             func(context.Context) vulnsource.Active { return vulnsource.Active{} },
		OnlineLookups:      func() bool { return false },
	}
	og := vulnsource.NewOwnGraph(e.keys, e.urls, nil)
	dir := t.TempDir()
	c := NewCore(Deps{Store: st, Bus: bus, ProjectDir: dir, Home: dir, Version: "1.2.3", Setup: svc, OwnGraph: og})
	mux := http.NewServeMux()
	auth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+svhToken {
				WriteError(w, &codedError{code: CodeUnauthorized, message: "unauthorized"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	if err := c.MountCore(mux, auth); err != nil {
		t.Fatal(err)
	}
	e.srv = httptest.NewServer(mux)
	t.Cleanup(e.srv.Close)
}

// call uses its own http.Client so two callers share nothing but the server.
func (e *svhEnv) call(cl *http.Client, method, path, body string) (int, string) {
	e.t.Helper()
	r, err := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+svhToken)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, err := cl.Do(r)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func svhStatus(t *testing.T, body string) setup.Status {
	t.Helper()
	var s setup.Status
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatalf("status body %q: %v", body, err)
	}
	return s
}

func (e *svhEnv) graphJSON(url, key string) string {
	b, _ := json.Marshal(map[string]string{"url": url, "key": key})
	return string(b)
}

func TestSetupVulnHTTP_TwoClientsSeeSameProgress(t *testing.T) {
	e := svhNew(t)
	a, b := &http.Client{Transport: &http.Transport{}}, &http.Client{Transport: &http.Transport{}}
	same := func(label string) setup.Status {
		t.Helper()
		ca, ba := e.call(a, "GET", "/api/setup/status", "")
		cb, bb := e.call(b, "GET", "/api/setup/status", "")
		if ca != 200 || cb != 200 || ba != bb {
			t.Fatalf("%s: a=%d %s b=%d %s", label, ca, ba, cb, bb)
		}
		return svhStatus(t, ba)
	}
	if s := same("initial"); s.Intel.Skipped || s.Dismissed || s.Finished {
		t.Fatalf("initial: %+v", s)
	}
	if code, body := e.call(a, "POST", "/api/setup/intel/skip", ""); code != 200 {
		t.Fatalf("skip: %d %s", code, body)
	}
	if s := same("skip"); !s.Intel.Skipped || !s.Steps.Intel {
		t.Fatalf("skip: %+v", s)
	}
	if code, body := e.call(b, "POST", "/api/setup/dismiss", ""); code != 200 {
		t.Fatalf("dismiss: %d %s", code, body)
	}
	if s := same("dismiss"); !s.Dismissed {
		t.Fatalf("dismiss: %+v", s)
	}
	e.providers = 1
	code, body := e.call(a, "POST", "/api/setup/finish", "")
	if code != 200 || !svhStatus(t, body).Finished {
		t.Fatalf("finish: %d %s", code, body)
	}
	if s := same("finish"); !s.Finished || !s.Dismissed || !s.Intel.Skipped {
		t.Fatalf("finish: %+v", s)
	}
	// Restart: reopen the database under a new server.
	e.start()
	if s := same("restart"); !s.Finished || !s.Dismissed || !s.Intel.Skipped {
		t.Fatalf("restart: %+v", s)
	}
}

func TestSetupVulnHTTP_FinishNeedsProvider(t *testing.T) {
	e := svhNew(t)
	c := &http.Client{}
	code, body := e.call(c, "POST", "/api/setup/finish", "")
	if code != 409 {
		t.Fatalf("0 providers: %d %s", code, body)
	}
	_, sb := e.call(c, "GET", "/api/setup/status", "")
	if svhStatus(t, sb).Finished {
		t.Fatal("finished despite 409")
	}
	e.providers = 1
	code, body = e.call(c, "POST", "/api/setup/finish", "")
	if code != 200 || !svhStatus(t, body).Finished {
		t.Fatalf("1 provider: %d %s", code, body)
	}
}

func TestSetupVulnHTTP_FinishStorageFailure(t *testing.T) {
	e := svhNew(t)
	e.providers = 1
	e.store.failFin = true
	c := &http.Client{}
	code, body := e.call(c, "POST", "/api/setup/finish", "")
	if code != 500 || !strings.Contains(body, "storage_failed") || strings.Contains(body, "disk full") {
		t.Fatalf("finish: %d %s", code, body)
	}
	_, sb := e.call(c, "GET", "/api/setup/status", "")
	if svhStatus(t, sb).Finished {
		t.Fatal("finished after failure")
	}
}

func TestSetupVulnHTTP_GraphTestCodes(t *testing.T) {
	e := svhNew(t)
	c := &http.Client{}
	post := func(url, key string) (int, string) {
		return e.call(c, "POST", "/api/vuln/graph/test", e.graphJSON(url, key))
	}
	check := func(label string, wantStatus int, wantSub, url, key string) {
		t.Helper()
		code, body := post(url, key)
		if code != wantStatus || !strings.Contains(body, wantSub) || strings.Contains(body, svhKey) {
			t.Fatalf("%s: %d %s", label, code, body)
		}
	}
	check("url_invalid", 400, "url_invalid", "ftp://nope", svhKey)
	check("ok", 200, `"ok":true`, e.graph.URL, svhKey)
	check("key_rejected", 200, `"code":"key_rejected"`, e.graph.URL, "wrong-key")
	e.graphBody = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`<html>not a graph</html>`)) }
	check("incompatible", 200, `"code":"incompatible_response"`, e.graph.URL, svhKey)
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	check("unreachable", 200, `"code":"unreachable"`, deadURL, svhKey)
}

func TestSetupVulnHTTP_GraphSave(t *testing.T) {
	e := svhNew(t)
	c := &http.Client{}
	put := func(url, key string) (int, string) { return e.call(c, "PUT", "/api/vuln/graph", e.graphJSON(url, key)) }
	noKey := func(body string) {
		t.Helper()
		if strings.Contains(body, svhKey) || strings.Contains(body, "wrong-key") {
			t.Fatalf("key leaked: %s", body)
		}
	}

	// Failing check: 400 with the code, nothing stored.
	code, body := put(e.graph.URL, "wrong-key")
	if code != 400 || !strings.Contains(body, "key_rejected") {
		t.Fatalf("rejected save: %d %s", code, body)
	}
	noKey(body)
	if _, ok, _ := e.keys.Get(context.Background()); ok {
		t.Fatal("key stored after failed check")
	}
	_, gb := e.call(c, "GET", "/api/vuln/graph", "")
	if strings.Contains(gb, `"configured":true`) {
		t.Fatalf("configured after failed save: %s", gb)
	}

	// Good save.
	code, body = put(e.graph.URL, svhKey)
	if code != 200 || !strings.Contains(body, `"configured":true`) {
		t.Fatalf("save: %d %s", code, body)
	}
	noKey(body)
	_, gb = e.call(c, "GET", "/api/vuln/graph", "")
	noKey(gb)
	prev := gb

	// URL store failure: 500 storage_failed, previous state unchanged.
	e.urls.fail = true
	other := httptest.NewServer(http.HandlerFunc(e.graphBody))
	defer other.Close()
	code, body = put(other.URL, svhKey)
	if code != 500 || !strings.Contains(body, "storage_failed") {
		t.Fatalf("storage save: %d %s", code, body)
	}
	noKey(body)
	if strings.Contains(body, "config write failed") {
		t.Fatalf("cause leaked: %s", body)
	}
	_, gb = e.call(c, "GET", "/api/vuln/graph", "")
	if gb != prev {
		t.Fatalf("state changed: %s != %s", gb, prev)
	}
	if k, _, _ := e.keys.Get(context.Background()); k.Reveal() != svhKey {
		t.Fatal("previous key not restored")
	}
}
