// Package local holds the providers for model servers that run on the
// user's machine (Ollama, LM Studio, vLLM). Each one speaks the
// OpenAI-compatible wire format through openaicompat, needs no key, and is
// usable only while its server lists at least one model.
//
// A Set probes every server every ProbeInterval, each request bounded by
// ProbeTimeout. A failed probe keeps the last list, so a short outage does
// not make the models flicker. No probe runs in a remote workspace.
package local

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

const (
	// ProbeInterval is the time between two probes of one server.
	ProbeInterval = 30 * time.Second
	// ProbeTimeout bounds one probe request.
	ProbeTimeout = time.Second
	// maxListBody caps the size of a model list response.
	maxListBody = 4 << 20
)

// preset describes one kind of local server.
type preset struct {
	id      string
	name    string
	base    string // default base URL, ending in /v1
	usesKey bool   // the server may be started with an API key
}

// Config configures one local provider.
type Config struct {
	// Endpoint returns providers.<id>.endpoint; empty uses the default
	// local address. It is read on every probe and request.
	Endpoint func() string
	// APIKey returns an optional key. It is used only by presets whose
	// server can require one (vLLM).
	APIKey func() string
	// Remote disables probing: the server address would name the remote
	// machine, not the user's.
	Remote bool
	// Client sends probes and requests; nil uses a default client.
	// Probes are bounded by ProbeTimeout through their context.
	Client *http.Client
	// OnList is called with the new list whenever it changes.
	OnList func(id, name string, models []catalog.Model)
}

// Provider is one local model server.
type Provider struct {
	p   preset
	cfg Config

	mu       sync.Mutex
	listBase string          // base URL the current list came from
	models   []catalog.Model // last successful list
	chat     *openaicompat.Provider
	chatBase string
}

var (
	_ provider.Provider    = (*Provider)(nil)
	_ provider.ModelLister = (*Provider)(nil)
)

func newProvider(p preset, cfg Config) *Provider {
	return &Provider{p: p, cfg: cfg}
}

func (l *Provider) ID() string { return l.p.id }

// Name is the display name of the server.
func (l *Provider) Name() string { return l.p.name }

// NeedsCredentials is false: a local server is usable without a key.
func (l *Provider) NeedsCredentials() bool { return false }

// BaseURL returns the configured endpoint, or the default local address.
func (l *Provider) BaseURL() string {
	if l.cfg.Endpoint != nil {
		if e := strings.TrimRight(strings.TrimSpace(l.cfg.Endpoint()), "/"); e != "" {
			return e
		}
	}
	return l.p.base
}

func (l *Provider) key() string {
	if !l.p.usesKey || l.cfg.APIKey == nil {
		return ""
	}
	return l.cfg.APIKey()
}

// Stream sends req to the server at the current base URL.
func (l *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	return l.compat().Stream(ctx, req)
}

// compat returns the openaicompat adapter for the current base URL,
// building a new one when the endpoint changed.
func (l *Provider) compat() *openaicompat.Provider {
	base := l.BaseURL()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.chat == nil || l.chatBase != base {
		cfg := openaicompat.Config{ID: l.p.id, BaseURL: base, Client: l.cfg.Client}
		if l.p.usesKey {
			cfg.APIKey = l.key
		}
		// Local servers have no prompt cache key and route to no upstreams,
		// so CacheKey and Gateway stay off.
		l.chat, l.chatBase = openaicompat.New(cfg), base
	}
	return l.chat
}

// listEntry is one model of an OpenAI-style GET /models answer. vLLM adds
// max_model_len; other servers may add context_length.
type listEntry struct {
	ID            string `json:"id"`
	MaxModelLen   int    `json:"max_model_len"`
	ContextLength int    `json:"context_length"`
}

// ListModels asks the server at the current base URL for its models,
// sorted by id. Tool support and prices are not reported, so they stay
// unknown (false, 0).
func (l *Provider) ListModels(ctx context.Context) ([]catalog.Model, error) {
	return l.list(ctx, l.BaseURL())
}

func (l *Provider) list(ctx context.Context, base string) ([]catalog.Model, error) {
	ctx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if k := l.key(); k != "" {
		req.Header.Set("Authorization", "Bearer "+k)
	}
	client := l.cfg.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%s: list models: status %d", l.p.id, resp.StatusCode)
	}
	var body struct {
		Data []listEntry `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxListBody)).Decode(&body); err != nil {
		return nil, fmt.Errorf("%s: list models: %w", l.p.id, err)
	}
	seen := map[string]bool{}
	out := make([]catalog.Model, 0, len(body.Data))
	for _, e := range body.Data {
		id := strings.TrimSpace(e.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ctxLen := e.MaxModelLen
		if ctxLen <= 0 {
			ctxLen = e.ContextLength
		}
		if ctxLen < 0 {
			ctxLen = 0
		}
		out = append(out, catalog.Model{
			ProviderID: l.p.id, ID: id, Name: id,
			Limit:        catalog.Limit{Context: ctxLen},
			Capabilities: catalog.Capabilities{Input: []string{"text"}, Output: []string{"text"}},
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Probe lists the models once and stores the result. A failure keeps the
// last list; a change of endpoint drops it first, because it belonged to
// another server. In a remote workspace Probe does nothing.
func (l *Provider) Probe(ctx context.Context) {
	if l.cfg.Remote {
		return
	}
	base := l.BaseURL()
	l.mu.Lock()
	if l.listBase != base {
		l.listBase = base
		if len(l.models) > 0 {
			l.models = nil
			l.notifyLocked()
		}
	}
	l.mu.Unlock()

	models, err := l.list(ctx, base)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.listBase != base || sameIDs(l.models, models) {
		return
	}
	l.models = models
	l.notifyLocked()
}

func (l *Provider) notifyLocked() {
	if l.cfg.OnList != nil {
		l.cfg.OnList(l.p.id, l.p.name, slices.Clone(l.models))
	}
}

func sameIDs(a, b []catalog.Model) bool {
	return slices.EqualFunc(a, b, func(x, y catalog.Model) bool {
		return x.ID == y.ID && x.Limit.Context == y.Limit.Context
	})
}

// Models returns the last successful list.
func (l *Provider) Models() []catalog.Model {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.models)
}

// Usable reports whether the last successful probe listed a model.
func (l *Provider) Usable() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.models) > 0
}

// Run probes now and then every interval until ctx ends.
func (l *Provider) Run(ctx context.Context, interval time.Duration) {
	if l.cfg.Remote {
		return
	}
	l.Probe(ctx)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.Probe(ctx)
		}
	}
}

// Options configures Register.
type Options struct {
	// Endpoint returns providers.<id>.endpoint for a provider id.
	Endpoint func(id string) string
	// APIKey returns the stored key of a provider id.
	APIKey func(id string) string
	Remote bool
	Client *http.Client
	OnList func(id, name string, models []catalog.Model)
}

// Set is the registered local providers.
type Set []*Provider

// Register adds ollama, lmstudio and vllm to r. They are always
// registered; whether they can be used depends on their probes.
func Register(r *provider.Registry, o Options) (Set, error) {
	cfg := func(id string) Config {
		c := Config{Remote: o.Remote, Client: o.Client, OnList: o.OnList}
		if o.Endpoint != nil {
			c.Endpoint = func() string { return o.Endpoint(id) }
		}
		if o.APIKey != nil {
			c.APIKey = func() string { return o.APIKey(id) }
		}
		return c
	}
	set := Set{
		NewOllama(cfg(OllamaID)),
		NewLMStudio(cfg(LMStudioID)),
		NewVLLM(cfg(VLLMID)),
	}
	for _, p := range set {
		if err := r.Register(p); err != nil {
			return nil, err
		}
	}
	return set, nil
}

// Run probes every provider of s until ctx ends.
func (s Set) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, p := range s {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.Run(ctx, ProbeInterval)
		}()
	}
	wg.Wait()
}

// Active is the activation check for modelpick: a local provider is active
// while its list is non-empty; any other id is left to its own rules
// (true).
func (s Set) Active(id string) bool {
	for _, p := range s {
		if p.ID() == id {
			return p.Usable()
		}
	}
	return true
}
