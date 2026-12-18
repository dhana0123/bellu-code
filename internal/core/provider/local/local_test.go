package local

import (
	"context"
	"errors"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// server is a fake local model server. Its answer to GET /v1/models can be
// changed while the test runs.
type server struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	body   string
	hits   atomic.Int32
	auth   atomic.Value // last Authorization header
}

func newServer(t *testing.T, body string) *server {
	t.Helper()
	s := &server{status: http.StatusOK, body: body}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.auth.Store(r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/v1/models":
			s.hits.Add(1)
			s.mu.Lock()
			status, body := s.status, s.body
			s.mu.Unlock()
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"+
				"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *server) set(status int, body string) {
	s.mu.Lock()
	s.status, s.body = status, body
	s.mu.Unlock()
}

func (s *server) base() string { return s.URL + "/v1" }

const twoModels = `{"object":"list","data":[{"id":"qwen3:8b","object":"model"},{"id":"llama3.2","max_model_len":32768},{"id":"llama3.2"},{"id":""}]}`

func fixed(v string) func() string { return func() string { return v } }

func TestDefaults(t *testing.T) {
	cases := []struct {
		p    *Provider
		id   string
		base string
	}{
		{NewOllama(Config{}), "ollama", "http://127.0.0.1:11434/v1"},
		{NewLMStudio(Config{}), "lmstudio", "http://127.0.0.1:1234/v1"},
		{NewVLLM(Config{}), "vllm", "http://127.0.0.1:8000/v1"},
	}
	for _, c := range cases {
		if c.p.ID() != c.id || c.p.BaseURL() != c.base || c.p.NeedsCredentials() {
			t.Errorf("%s: id %q base %q needs key %v", c.id, c.p.ID(), c.p.BaseURL(), c.p.NeedsCredentials())
		}
		if c.p.Usable() {
			t.Errorf("%s: usable before any probe", c.id)
		}
	}
	p := NewOllama(Config{Endpoint: fixed(" http://host:1/v1/ ")})
	if got := p.BaseURL(); got != "http://host:1/v1" {
		t.Errorf("configured endpoint: got %q", got)
	}
}

func TestListModels(t *testing.T) {
	s := newServer(t, twoModels)
	p := NewVLLM(Config{Endpoint: fixed(s.base())})
	got, err := p.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "llama3.2" || got[1].ID != "qwen3:8b" {
		t.Fatalf("models = %+v", got)
	}
	if got[0].ProviderID != "vllm" || got[0].Limit.Context != 32768 || got[1].Limit.Context != 0 {
		t.Errorf("details = %+v", got)
	}
	if got[0].ReleaseDate != "" || got[0].Capabilities.Input[0] != "text" {
		t.Errorf("capabilities = %+v", got[0])
	}

	s.set(http.StatusInternalServerError, "boom")
	if _, err := p.ListModels(context.Background()); err == nil {
		t.Error("want error on status 500")
	}
	s.set(http.StatusOK, "not json")
	if _, err := p.ListModels(context.Background()); err == nil {
		t.Error("want error on a bad body")
	}
}

func TestListTimeout(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) })
	p := NewOllama(Config{Endpoint: fixed(slow.URL + "/v1")})
	start := time.Now()
	_, err := p.ListModels(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	if d := time.Since(start); d < ProbeTimeout || d > ProbeTimeout+2*time.Second {
		t.Errorf("took %v, want about %v", d, ProbeTimeout)
	}
}

func TestProbeKeepsLastList(t *testing.T) {
	s := newServer(t, twoModels)
	var lists [][]catalog.Model
	p := NewOllama(Config{Endpoint: fixed(s.base()), OnList: func(id, name string, m []catalog.Model) {
		if id != "ollama" || name != "Ollama" {
			t.Errorf("OnList(%q, %q)", id, name)
		}
		lists = append(lists, m)
	}})
	ctx := context.Background()
	p.Probe(ctx)
	if !p.Usable() || len(p.Models()) != 2 || len(lists) != 1 {
		t.Fatalf("after first probe: usable %v models %d notified %d", p.Usable(), len(p.Models()), len(lists))
	}
	p.Probe(ctx) // same list: no notification
	s.set(http.StatusBadGateway, "")
	p.Probe(ctx) // failure: keep the last list
	if !p.Usable() || len(p.Models()) != 2 || len(lists) != 1 {
		t.Fatalf("after failure: usable %v models %d notified %d", p.Usable(), len(p.Models()), len(lists))
	}
	s.Close()
	p.Probe(ctx) // server gone: keep the last list
	if !p.Usable() {
		t.Fatal("unreachable server dropped the list")
	}
}

func TestProbeEmptyListIsNotUsable(t *testing.T) {
	s := newServer(t, twoModels)
	p := NewLMStudio(Config{Endpoint: fixed(s.base())})
	p.Probe(context.Background())
	if !p.Usable() {
		t.Fatal("want usable")
	}
	s.set(http.StatusOK, `{"data":[]}`)
	p.Probe(context.Background())
	if p.Usable() || len(p.Models()) != 0 {
		t.Fatalf("an empty list kept the provider usable: %+v", p.Models())
	}
}

func TestProbeEndpointChangeDropsList(t *testing.T) {
	a := newServer(t, twoModels)
	b := newServer(t, `{"data":[{"id":"other"}]}`)
	var mu sync.Mutex
	endpoint := a.base()
	p := NewOllama(Config{Endpoint: func() string { mu.Lock(); defer mu.Unlock(); return endpoint }})
	p.Probe(context.Background())
	b.Close() // the new endpoint does not answer
	mu.Lock()
	endpoint = b.base()
	mu.Unlock()
	p.Probe(context.Background())
	if p.Usable() {
		t.Fatalf("list of the old endpoint kept: %+v", p.Models())
	}
}

func TestRemoteDoesNotProbe(t *testing.T) {
	s := newServer(t, twoModels)
	p := NewOllama(Config{Endpoint: fixed(s.base()), Remote: true})
	p.Probe(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.Run(ctx, time.Millisecond)
	if n := s.hits.Load(); n != 0 || p.Usable() {
		t.Fatalf("remote workspace probed %d times (usable %v)", n, p.Usable())
	}
}

func TestRunProbesRepeatedly(t *testing.T) {
	s := newServer(t, `{"data":[]}`)
	p := NewOllama(Config{Endpoint: fixed(s.base())})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx, 10*time.Millisecond); close(done) }()
	s.set(http.StatusOK, twoModels)
	deadline := time.After(5 * time.Second)
	for !p.Usable() {
		select {
		case <-deadline:
			t.Fatal("Run never picked up the new list")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	<-done
}

func TestStreamAndKeys(t *testing.T) {
	s := newServer(t, twoModels)
	collect := func(p *Provider) string {
		var text strings.Builder
		for part, err := range p.Stream(context.Background(), provider.Request{Model: "llama3.2",
			Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}}}) {
			if err != nil {
				t.Fatal(err)
			}
			if d, ok := part.(provider.TextDelta); ok {
				text.WriteString(d.Text)
			}
		}
		return text.String()
	}
	o := NewOllama(Config{Endpoint: fixed(s.base()), APIKey: fixed("secret")})
	if got := collect(o); got != "hi" {
		t.Fatalf("ollama text = %q", got)
	}
	if a := s.auth.Load(); a != "" {
		t.Errorf("ollama sent Authorization %q", a)
	}
	v := NewVLLM(Config{Endpoint: fixed(s.base()), APIKey: fixed("secret")})
	if got := collect(v); got != "hi" {
		t.Fatalf("vllm text = %q", got)
	}
	if a := s.auth.Load(); a != "Bearer secret" {
		t.Errorf("vllm Authorization = %q", a)
	}
	v.Probe(context.Background())
	if a := s.auth.Load(); a != "Bearer secret" {
		t.Errorf("vllm probe Authorization = %q", a)
	}
}

// TestModelpick checks the whole path: the probed list reaches the catalog,
// makes the provider usable, and its models rank after dated ones.
func TestModelpick(t *testing.T) {
	s := newServer(t, `{"data":[]}`)
	cat, err := catalog.New(catalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	reg := provider.NewRegistry()
	set, err := Register(reg, Options{
		Endpoint: func(id string) string {
			if id == OllamaID {
				return s.base()
			}
			return "http://127.0.0.1:1/v1" // nothing listens here
		},
		OnList: cat.SetLive,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := reg.IDs(); strings.Join(got, ",") != "lmstudio,ollama,vllm" {
		t.Fatalf("registered %v", got)
	}
	var keyed map[string]bool
	r := modelpick.New(modelpick.Inputs{
		Config:      func() config.Config { return config.Config{} },
		Providers:   reg,
		Credentials: hasKey(func(id string) bool { return keyed[id] }),
		Active:      set.Active,
		Models:      func(c config.Config) []catalog.Model { return cat.Models(c.Providers) },
	})
	ollamaModels := func() int {
		n := 0
		for _, m := range cat.Models(nil) {
			if m.ProviderID == OllamaID {
				n++
			}
		}
		return n
	}

	for _, p := range set {
		p.Probe(context.Background())
	}
	if r.Usable(OllamaID) || ollamaModels() != 0 {
		t.Fatal("ollama with an empty list counts as usable")
	}
	if _, err := r.Default(); !errors.Is(err, modelpick.ErrNoModel) {
		t.Fatalf("Default = %v, want ErrNoModel", err)
	}

	s.set(http.StatusOK, twoModels)
	set[0].Probe(context.Background())
	if !r.Usable(OllamaID) || r.Usable(LMStudioID) || r.Usable(VLLMID) || ollamaModels() != 2 {
		t.Fatalf("usable: ollama %v lmstudio %v vllm %v; listed %d",
			r.Usable(OllamaID), r.Usable(LMStudioID), r.Usable(VLLMID), ollamaModels())
	}
	ch, err := r.Default()
	if err != nil || ch.ProviderID != OllamaID || ch.ModelID != "llama3.2" {
		t.Fatalf("Default = %+v, %v", ch, err)
	}

	// A keyed provider with dated models goes first; local models have no
	// release date and rank last.
	keyed = map[string]bool{"anthropic": true}
	if err := reg.Register(keyedStub("anthropic")); err != nil {
		t.Fatal(err)
	}
	ch, err = r.Default()
	if err != nil || ch.ProviderID != "anthropic" {
		t.Fatalf("Default with a key = %+v, %v", ch, err)
	}
}

type hasKey func(string) bool

func (h hasKey) HasCredentials(id string) bool { return h(id) }

type keyedStub string

func (k keyedStub) ID() string           { return string(k) }
func (keyedStub) NeedsCredentials() bool { return true }
func (keyedStub) Stream(context.Context, provider.Request) iter.Seq2[provider.Part, error] {
	return func(func(provider.Part, error) bool) {}
}
