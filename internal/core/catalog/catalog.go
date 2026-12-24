// Package catalog holds the Model_Catalog: a bundled snapshot, a refresh
// from endpoints.catalog every RefreshInterval, and the merged view with
// Bellu_Config.
package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	catalogdata "github.com/dhana0123/bellu-code/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
)

const (
	// FetchTimeout is how long one remote fetch may take.
	FetchTimeout = 10 * time.Second
	// RefreshInterval is the time between remote fetches.
	RefreshInterval = 5 * time.Minute
	// maxBody caps the size of a remote catalog.
	maxBody = 64 << 20
)

// Limit holds token limits. Zero means unknown.
type Limit struct {
	Context int `json:"context"`
	Input   int `json:"input,omitempty"`
	Output  int `json:"output"`
}

// Cost holds USD prices per million tokens.
type Cost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read,omitempty"`
	CacheWrite float64 `json:"cache_write,omitempty"`
	// Tiers are context-size price overrides; omitted fields keep the base price.
	Tiers []CostTier `json:"tiers,omitempty"`
}

// CostTier overrides prices once a request's input exceeds OverTokens.
type CostTier struct {
	OverTokens int      `json:"over_tokens"`
	Input      *float64 `json:"input,omitempty"`
	Output     *float64 `json:"output,omitempty"`
	CacheRead  *float64 `json:"cache_read,omitempty"`
	CacheWrite *float64 `json:"cache_write,omitempty"`
}

// Capabilities are the model feature flags.
type Capabilities struct {
	Tools       bool     `json:"tools"`
	Reasoning   bool     `json:"reasoning"`
	Attachment  bool     `json:"attachment"`
	Temperature bool     `json:"temperature"`
	Input       []string `json:"input,omitempty"`
	Output      []string `json:"output,omitempty"`
}

// Model is one catalog entry as stored in a snapshot. ProviderID and ID are
// filled in by Merge.
type Model struct {
	ProviderID   string       `json:"provider_id"`
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Limit        Limit        `json:"limit"`
	Cost         Cost         `json:"cost"`
	Capabilities Capabilities `json:"capabilities"`
	Disabled     bool         `json:"disabled,omitempty"`
	// ReleaseDate is "YYYY-MM-DD" when known; the Default_Model fallback
	// prefers the newest release.
	ReleaseDate string `json:"release_date,omitempty"`

	Family string `json:"family,omitempty"`
	// Status is "", "alpha", "beta" or "deprecated".
	Status string `json:"status,omitempty"`
	// Route holds the effective routing values: the model-level provider
	// override when set, else the provider value.
	Route RouteFields `json:"route,omitempty"`
	// Supports are the reasoning options as models.dev states them.
	Supports []Support `json:"supports,omitempty"`
	// ReasoningField is the interleaved field to echo back ("" when none).
	ReasoningField string `json:"reasoning_field,omitempty"`
	// MaxTokensField is "max_tokens" or "max_completion_tokens" ("" = unset).
	MaxTokensField string `json:"max_tokens_field,omitempty"`
}

// RouteFields are the SDK package, base URL and API shape of a model.
type RouteFields struct {
	NPM   string `json:"npm,omitempty"`
	API   string `json:"api,omitempty"`   // base URL
	Shape string `json:"shape,omitempty"` // "responses" | "completions" | ""
}

// Support is one reasoning control, in the shape of variant.ts Support.
type Support struct {
	Type      string   `json:"type"`                 // "effort" | "toggle" | "budget_tokens"
	Values    []string `json:"values,omitempty"`     // effort values, "default" and null removed
	HasValues bool     `json:"has_values,omitempty"` // tells nil from empty
	Min       *int     `json:"min,omitempty"`
	Max       *int     `json:"max,omitempty"`
}

func (m Model) clone() Model {
	m.Supports = slices.Clone(m.Supports)
	for i := range m.Supports {
		m.Supports[i].Values = slices.Clone(m.Supports[i].Values)
	}
	m.Capabilities.Input = slices.Clone(m.Capabilities.Input)
	m.Capabilities.Output = slices.Clone(m.Capabilities.Output)
	return m
}

// ProviderInfo is the catalog view of a provider.
type ProviderInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SnapshotProvider is one provider of a Snapshot.
type SnapshotProvider struct {
	Name   string
	NPM    string   // provider-level package
	API    string   // provider-level base URL
	Env    []string // credential variable names
	Models map[string]Model
}

// Snapshot is a parsed catalog keyed by provider id.
type Snapshot map[string]SnapshotProvider

type wireModel struct {
	Name         string       `json:"name"`
	Limit        Limit        `json:"limit"`
	Cost         Cost         `json:"cost"`
	Capabilities Capabilities `json:"capabilities"`
	ReleaseDate  string       `json:"release_date"`

	Family         string      `json:"family,omitempty"`
	Status         string      `json:"status,omitempty"`
	Route          RouteFields `json:"route,omitempty"`
	Supports       []Support   `json:"supports,omitempty"`
	ReasoningField string      `json:"reasoning_field,omitempty"`
	MaxTokensField string      `json:"max_tokens_field,omitempty"`
}

type wireProvider struct {
	Name   string                     `json:"name"`
	NPM    string                     `json:"npm,omitempty"`
	API    string                     `json:"api,omitempty"`
	Env    []string                   `json:"env,omitempty"`
	Models map[string]json.RawMessage `json:"models"`
}

type wireCatalog struct {
	Providers map[string]json.RawMessage `json:"providers"`
}

// Parse decodes catalog content. A provider or model that does not decode, or
// that has negative numbers or no id, is skipped. Parse fails when the content
// is not a catalog or contains no usable model.
func Parse(data []byte) (Snapshot, error) {
	var w wireCatalog
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("catalog is not valid JSON: %w", err)
	}
	if w.Providers == nil {
		// No providers object: the models.dev layout, one key per provider.
		var top map[string]json.RawMessage
		if json.Unmarshal(data, &top) != nil || len(top) == 0 {
			return nil, errors.New("catalog has no providers object")
		}
		return parseModelsDev(top)
	}
	snap := Snapshot{}
	n := 0
	for pid, raw := range w.Providers {
		var wp wireProvider
		if pid == "" || json.Unmarshal(raw, &wp) != nil {
			continue
		}
		p := SnapshotProvider{Name: wp.Name, NPM: wp.NPM, API: wp.API, Env: wp.Env, Models: map[string]Model{}}
		for mid, mraw := range wp.Models {
			var wm wireModel
			if mid == "" || json.Unmarshal(mraw, &wm) != nil {
				continue
			}
			m, ok := finishModel(pid, mid, wm)
			if !ok {
				continue
			}
			p.Models[mid] = m
			n++
		}
		if len(p.Models) > 0 {
			snap[pid] = p
		}
	}
	if n == 0 {
		return nil, errors.New("catalog has no usable models")
	}
	return snap, nil
}

// finishModel is the one model builder behind both layouts. It reports false
// for a model with negative numbers. It defaults the name to the id and infers
// Attachment from the input modalities.
func finishModel(pid, mid string, f wireModel) (Model, bool) {
	if !valid(f) {
		return Model{}, false
	}
	if f.Name == "" {
		f.Name = mid
	}
	if !f.Capabilities.Attachment && hasAttachmentInput(f.Capabilities.Input) {
		f.Capabilities.Attachment = true
	}
	return Model{
		ProviderID: pid, ID: mid, Name: f.Name, Limit: f.Limit, Cost: f.Cost,
		Capabilities: f.Capabilities, ReleaseDate: f.ReleaseDate,
		Family: f.Family, Status: f.Status, Route: f.Route, Supports: f.Supports,
		ReasoningField: f.ReasoningField, MaxTokensField: f.MaxTokensField,
	}, true
}

func valid(m wireModel) bool {
	return m.Limit.Context >= 0 && m.Limit.Input >= 0 && m.Limit.Output >= 0 &&
		m.Cost.Input >= 0 && m.Cost.Output >= 0 && m.Cost.CacheRead >= 0 && m.Cost.CacheWrite >= 0 && validTiers(m.Cost.Tiers)
}

// Bundled parses the embedded snapshot.
func Bundled() (Snapshot, error) { return Parse(catalogdata.Snapshot) }

// Options configures a Catalog.
type Options struct {
	URL    string       // endpoints.catalog; empty means unset
	Client *http.Client // defaults to a client without its own timeout
	Logger *log.Logger  // defaults to log.Default()
	// CacheDir is the Catalog_Cache directory (inside the Bellu data dir).
	// Empty disables the disk cache.
	CacheDir string
}

// Catalog serves the current snapshot. It is safe for concurrent use.
type Catalog struct {
	bundled Snapshot
	client  *http.Client
	logger  *log.Logger

	mu        sync.RWMutex
	url       string
	current   Snapshot
	remote    bool   // current came from the remote source
	lastCause string // last warning cause, to avoid repeating it each refresh
	// kick wakes Run after SetURL so a new source is fetched at once.
	kick chan struct{}
	// live holds the model lists reported by local servers (see SetLive).
	live map[string]SnapshotProvider
	// cache is the disk cache; zero dir means disabled.
	cache diskCache
}

// New returns a Catalog that starts on the bundled snapshot.
func New(opts Options) (*Catalog, error) {
	b, err := Bundled()
	if err != nil {
		return nil, fmt.Errorf("bundled catalog: %w", err)
	}
	c := &Catalog{bundled: b, current: b, url: opts.URL, client: opts.Client, logger: opts.Logger, kick: make(chan struct{}, 1)}
	if c.client == nil {
		c.client = &http.Client{}
	}
	if c.logger == nil {
		c.logger = log.Default()
	}
	if opts.CacheDir != "" {
		c.cache = diskCache{dir: opts.CacheDir}
		// Load the cache before the first refresh; any problem means bundled.
		if cd, ok := c.cache.Load(opts.URL); ok {
			if snap, perr := Parse(cd.Body); perr == nil {
				c.current, c.remote = snap, true
			}
		}
	}
	return c, nil
}

// SetURL changes the remote source, for example after a config reload. When
// the source changes, a running Run fetches from it at once.
func (c *Catalog) SetURL(u string) {
	c.mu.Lock()
	changed := c.url != u
	c.url = u
	c.mu.Unlock()
	if changed {
		select {
		case c.kick <- struct{}{}:
		default:
		}
	}
}

// Snapshot returns the current parsed catalog. Callers must not modify it.
func (c *Catalog) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.current
}

// Remote reports whether the current content came from the remote source.
func (c *Catalog) Remote() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.remote
}

// Models returns the merged view: catalog entries with providers.<id>.models.<model>
// from the config applied on top.
func (c *Catalog) Models(providers map[string]config.Provider) []Model {
	return Merge(c.view(), providers)
}

// Providers returns the merged provider list.
func (c *Catalog) Providers(providers map[string]config.Provider) []ProviderInfo {
	return MergeProviders(c.view(), providers)
}

// ErrNoSource is returned by Refresh when endpoints.catalog is not set.
var ErrNoSource = errors.New("endpoints.catalog is not set")

// Refresh fetches the remote catalog once and makes it current. When
// endpoints.catalog is unset, the bundled snapshot becomes current again and
// ErrNoSource is returned without a warning. On any other failure the current
// catalog (the last good one) stays, a warning names the cause once per
// distinct cause, and the cause is returned. Live lists (SetLive) are kept.
func (c *Catalog) Refresh(ctx context.Context) error {
	c.mu.RLock()
	u := c.url
	c.mu.RUnlock()

	if strings.TrimSpace(u) == "" {
		c.mu.Lock()
		if c.url == u {
			c.current, c.remote, c.lastCause = c.bundled, false, ""
		}
		c.mu.Unlock()
		return ErrNoSource
	}
	var cd cached
	var haveCache bool
	if c.cache.dir != "" {
		cd, haveCache = c.cache.Load(u)
	}
	etag := ""
	if haveCache {
		etag = cd.ETag
	}
	res, err := fetchConditional(ctx, c.client, u, etag)
	snap := res.Snap
	if err == nil && res.NotModified {
		if !haveCache {
			err = errors.New("catalog fetch returned HTTP 304 without a cache")
		} else if snap, err = Parse(cd.Body); err != nil {
			err = fmt.Errorf("cached catalog cannot be parsed: %w", err)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.url != u {
		// The source changed during the fetch; the result is for the old one.
		return errors.New("endpoints.catalog changed during the fetch")
	}
	if err != nil {
		if msg := err.Error(); msg != c.lastCause {
			c.lastCause = msg
			c.logger.Printf("warning: model catalog: keeping the current catalog: %s", msg)
		}
		return err
	}
	c.current, c.remote, c.lastCause = snap, true, ""
	if c.cache.dir != "" {
		var cerr error
		if res.NotModified {
			cerr = c.cache.Touch(u)
		} else {
			cerr = c.cache.Store(cached{URL: u, Body: res.Body, ETag: res.ETag})
		}
		if cerr != nil {
			c.logger.Printf("warning: model catalog: cache write failed: %s", cerr)
		}
	}
	return nil
}

// Run refreshes now, then every RefreshInterval and after each source change,
// until ctx ends.
func (c *Catalog) Run(ctx context.Context) {
	c.runEvery(ctx, RefreshInterval)
}

func (c *Catalog) runEvery(ctx context.Context, d time.Duration) {
	_ = c.Refresh(ctx)
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = c.Refresh(ctx)
		case <-c.kick:
			_ = c.Refresh(ctx)
			t.Reset(d)
		}
	}
}

// Fetch downloads the catalog at raw with client (nil means a default client)
// within FetchTimeout and parses it with Parse.
func Fetch(ctx context.Context, client *http.Client, raw string) (Snapshot, error) {
	res, err := fetchConditional(ctx, client, raw, "")
	if err != nil {
		return nil, err
	}
	return res.Snap, nil
}

// fetchResult is the outcome of a conditional fetch.
type fetchResult struct {
	Snap        Snapshot
	Body        []byte // trimmed body of a 200
	ETag        string
	NotModified bool // 304: the caller keeps its cached document
}

// fetchConditional is Fetch with an optional If-None-Match value.
func fetchConditional(ctx context.Context, client *http.Client, raw, etag string) (fetchResult, error) {
	if strings.TrimSpace(raw) == "" {
		return fetchResult{}, ErrNoSource
	}
	if client == nil {
		client = &http.Client{}
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fetchResult{}, errors.New("endpoints.catalog is not an absolute http or https URL")
	}
	ctx, cancel := context.WithTimeout(ctx, FetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fetchResult{}, fmt.Errorf("endpoints.catalog request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fetchResult{}, fmt.Errorf("catalog fetch timed out after %s", FetchTimeout)
		}
		return fetchResult{}, fmt.Errorf("catalog fetch failed: %s", errText(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && etag != "" {
		return fetchResult{NotModified: true}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return fetchResult{}, fmt.Errorf("catalog fetch returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fetchResult{}, fmt.Errorf("catalog fetch timed out after %s", FetchTimeout)
		}
		return fetchResult{}, fmt.Errorf("catalog read failed: %s", errText(err))
	}
	if len(body) > maxBody {
		return fetchResult{}, errors.New("catalog content is too large")
	}
	body = bytes.TrimSpace(body)
	snap, err := Parse(body)
	if err != nil {
		return fetchResult{}, fmt.Errorf("catalog content cannot be parsed: %w", err)
	}
	return fetchResult{Snap: snap, Body: body, ETag: resp.Header.Get("ETag")}, nil
}

// errText drops the request URL that net/http adds to its errors.
func errText(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

func validTiers(ts []CostTier) bool {
	for _, t := range ts {
		if t.OverTokens < 0 || neg(t.Input) || neg(t.Output) || neg(t.CacheRead) || neg(t.CacheWrite) {
			return false
		}
	}
	return true
}

func neg(p *float64) bool { return p != nil && *p < 0 }
