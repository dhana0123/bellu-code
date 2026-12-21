// Package bskgcache keeps a local cache of BSKG vulnerability knowledge in the
// Bellu_Graph. It watches package and dependency entities, looks each
// versionless purl up in BSKG at most once per TTL, and writes one
// Observation_Batch per package. Screens read only the graph, so they never
// wait on BSKG. The API key is used only for the Authorization header; it is
// never logged and never part of Status.
package bskgcache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/bskgschema"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
	"github.com/dhana0123/bellu-code/internal/redact"
)

// Defaults match the bskg.* config defaults.
const (
	DefaultTTLHours          = 24
	DefaultBatchSize         = 100
	DefaultRequestsPerMinute = 60
	DefaultBackoffInitial    = time.Minute
	DefaultBackoffMax        = 60 * time.Minute
	DefaultSweepInterval     = 15 * time.Minute
)

const redactedKey = "[redacted]"

// Key is the BSKG API key. It prints as [redacted] in every format.
type Key string

func (Key) String() string               { return redactedKey }
func (Key) GoString() string             { return redactedKey }
func (Key) Format(f fmt.State, _ rune)   { _, _ = f.Write([]byte(redactedKey)) }
func (Key) MarshalJSON() ([]byte, error) { return []byte(`"` + redactedKey + `"`), nil }
func (Key) MarshalText() ([]byte, error) { return []byte(redactedKey), nil }

// Config is the resolved bskg.* setting. Zero numeric fields take the defaults.
type Config struct {
	URL               string
	Key               Key
	TTL               time.Duration
	BatchSize         int
	RequestsPerMinute int
	BackoffInitial    time.Duration
	BackoffMax        time.Duration
	// OnUnauthorized runs when the graph rejects the key (401 or 403).
	OnUnauthorized func() `json:"-"`
}

func (c Config) withDefaults() Config {
	if c.TTL <= 0 {
		c.TTL = DefaultTTLHours * time.Hour
	}
	if c.BatchSize < 1 {
		c.BatchSize = DefaultBatchSize
	}
	if c.RequestsPerMinute < 1 {
		c.RequestsPerMinute = DefaultRequestsPerMinute
	}
	if c.BackoffInitial <= 0 {
		c.BackoffInitial = DefaultBackoffInitial
	}
	if c.BackoffMax <= 0 {
		c.BackoffMax = DefaultBackoffMax
	}
	return c
}

func (c Config) configured() bool { return strings.TrimSpace(string(c.Key)) != "" }

// Looker is the BSKG operation the collector needs. *bskg.Client implements it.
type Looker interface {
	AffectedPackages(ctx context.Context, purl string) (bskg.Result, error)
}

// Options builds a Collector.
type Options struct {
	Engine graph.Engine
	Config Config
	Logger *slog.Logger
	// Looker overrides the BSKG client (tests). Nil builds one from Config.
	Looker Looker
	// SweepInterval overrides the 15-minute sweep. Zero means the default.
	SweepInterval time.Duration
	// Now overrides the clock. Nil means time.Now.
	Now func() time.Time
}

// Collector is the BSKG cache collector.
type Collector struct {
	eng   graph.Engine
	log   *slog.Logger
	sweep time.Duration
	now   func() time.Time
	queue *queue
	state *tracker
	wake  chan struct{}

	mu           sync.Mutex
	cfg          Config
	looker       Looker
	customLooker bool
	lim          *rate.Limiter
	warnedNoKey  bool
}

// New returns a collector. It does nothing until Run.
func New(o Options) *Collector {
	c := &Collector{
		eng: o.Engine, log: o.Logger, sweep: o.SweepInterval, now: o.Now,
		queue: newQueue(), state: newTracker(), wake: make(chan struct{}, 1),
	}
	if c.log == nil {
		c.log = slog.Default()
	}
	if c.sweep <= 0 {
		c.sweep = DefaultSweepInterval
	}
	if c.now == nil {
		c.now = time.Now
	}
	if o.Looker != nil {
		c.looker, c.customLooker = o.Looker, true
	}
	c.SetConfig(o.Config)
	return c
}

// SetConfig replaces the settings (hot reload, key set or cleared).
func (c *Collector) SetConfig(cfg Config) {
	cfg = cfg.withDefaults()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = cfg
	c.lim = newLimiter(cfg.RequestsPerMinute)
	if !c.customLooker {
		c.looker = bskg.New(bskg.Config{URL: cfg.URL, Key: string(cfg.Key), OnUnauthorized: cfg.OnUnauthorized})
	}
	if cfg.configured() {
		c.warnedNoKey = false
	}
}

// Status reports the cache state for the status route.
func (c *Collector) Status() Status {
	cfg, _, _ := c.settings()
	return c.state.snapshot(c.now(), cfg.TTL, cfg.configured())
}

func (c *Collector) settings() (Config, Looker, *rate.Limiter) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg, c.looker, c.lim
}

// logf writes one scrubbed log line. The key is removed first, then the copied
// redact.Text hides anything else that looks like a secret.
func (c *Collector) logf(level slog.Level, cfg Config, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if k := strings.TrimSpace(string(cfg.Key)); k != "" {
		msg = strings.ReplaceAll(msg, k, redactedKey)
	}
	if s, err := redact.Text(msg); err == nil {
		msg = s
	} else {
		msg = redact.FailedPlaceholder
	}
	c.log.Log(context.Background(), level, msg)
}

// Run subscribes to the change feed and runs the sweep until ctx ends.
func (c *Collector) Run(ctx context.Context) {
	var wg sync.WaitGroup
	if ext, ok := graph.ExtendedOf(c.eng); ok {
		for _, kind := range []string{"package", "dependency"} {
			wg.Add(1)
			go func() { defer wg.Done(); c.follow(ctx, ext, kind) }()
		}
	}
	c.RunOnce(ctx)
	t := time.NewTicker(c.sweep)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-t.C:
			c.RunOnce(ctx)
		case <-c.wake:
			c.drain(ctx)
		}
	}
}

// RunOnce runs one sweep and then drains the queue.
func (c *Collector) RunOnce(ctx context.Context) {
	c.Sweep(ctx)
	c.drain(ctx)
}

// follow turns change events of one entity kind into queued purls. It
// resubscribes after the feed ends; the sweep covers anything missed.
func (c *Collector) follow(ctx context.Context, ext graph.Extended, kind string) {
	for ctx.Err() == nil {
		sub, err := ext.Subscribe(ctx, graph.SubscribeOpts{Subject: graph.SubjectEntity, EntityKind: kind})
		if err == nil {
			c.consume(ctx, sub)
			sub.Close()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func (c *Collector) consume(ctx context.Context, sub graph.Subscription) {
	for {
		select {
		case <-ctx.Done():
			return
		case ch, ok := <-sub.C():
			if !ok {
				return
			}
			if ch.Kind == graph.ChangeRemoved {
				continue
			}
			e, err := c.eng.Query().Entity(ctx, ch.Entity, nil)
			if err != nil {
				continue
			}
			if c.enqueue(e) {
				select {
				case c.wake <- struct{}{}:
				default:
				}
			}
		}
	}
}

// purlOf returns the versionless purl of a package or dependency entity.
func purlOf(e graph.Entity) (string, bool) {
	raw, _ := e.Attributes["purl"].(string)
	p := bskg.StripPurlVersion(strings.TrimSpace(raw))
	if !strings.HasPrefix(p, "pkg:") {
		return "", false
	}
	return p, true
}

// enqueue queues e when it needs a lookup. It reports whether a purl was added.
func (c *Collector) enqueue(e graph.Entity) bool {
	if e.Type != "package" && e.Type != "dependency" {
		return false
	}
	purl, ok := purlOf(e)
	if !ok {
		return false
	}
	cfg, _, _ := c.settings()
	if !c.state.due(purl, c.now(), cfg.TTL) {
		// Fresh or backing off: remember nothing, send nothing.
		return false
	}
	return c.queue.add(purl, string(e.ID))
}

// Sweep reads the graph, records cached lookups, and queues every package whose
// lookup is missing or older than the TTL and not backing off.
func (c *Collector) Sweep(ctx context.Context) {
	q := c.eng.Query()
	var cursor string
	for ctx.Err() == nil {
		pg, err := q.Find(ctx, graph.FindQuery{Type: bskgschema.KindLookup, Paging: graph.Paging{PageSize: graph.MaxPageSize, Cursor: cursor}})
		if err != nil {
			break
		}
		for _, e := range pg.Items {
			purl, _ := e.Attributes["purl"].(string)
			if s, _ := e.Attributes["fetched_at"].(string); purl != "" && s != "" {
				if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
					c.state.observe(purl, t)
				}
			}
		}
		if pg.NextCursor == "" {
			break
		}
		cursor = pg.NextCursor
	}
	for _, kind := range []string{"package", "dependency"} {
		cursor = ""
		for ctx.Err() == nil {
			pg, err := q.Find(ctx, graph.FindQuery{Type: kind, Paging: graph.Paging{PageSize: graph.MaxPageSize, Cursor: cursor}})
			if err != nil {
				break
			}
			for _, e := range pg.Items {
				c.enqueue(e)
			}
			if pg.NextCursor == "" {
				break
			}
			cursor = pg.NextCursor
		}
	}
}

// drain looks up queued packages in groups of BatchSize. Without a key it
// sends nothing and logs one line naming bskg.api_key.
func (c *Collector) drain(ctx context.Context) {
	for ctx.Err() == nil && c.queue.len() > 0 {
		cfg, looker, lim := c.settings()
		if !cfg.configured() {
			c.mu.Lock()
			warn := !c.warnedNoKey
			c.warnedNoKey = true
			c.mu.Unlock()
			if warn {
				c.logf(slog.LevelInfo, cfg, "bskg cache idle: set bskg.api_key to enable vulnerability lookups")
			}
			c.queue.take(0)
			return
		}
		for _, it := range c.queue.take(cfg.BatchSize) {
			if waitLimiter(ctx, lim) != nil {
				return
			}
			c.lookup(ctx, cfg, looker, it)
		}
	}
}

// lookup fetches one package and applies one batch, or records the failure and
// leaves the cached data untouched.
func (c *Collector) lookup(ctx context.Context, cfg Config, looker Looker, it *item) {
	res, err := looker.AffectedPackages(ctx, it.purl)
	now := c.now().UTC()
	var vulns []vuln
	if errors.Is(err, bskg.ErrNotFound) {
		err = nil // BSKG knows no vulnerabilities for this package: cache the empty answer
	} else if err == nil {
		vulns, err = parseVulns(res.Body)
	}
	if err == nil {
		var b batch.Batch
		if b, err = buildBatch(it, vulns, now); err == nil {
			_, err = c.eng.Ingest().Apply(ctx, b)
			if err != nil {
				err = errApply
			}
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		if bskg.Cause(err) == bskg.CauseNotConfigured {
			return
		}
		cause := causeOf(err)
		wait := c.state.failure(it.purl, now, cfg.BackoffInitial, cfg.BackoffMax, cause)
		c.logf(slog.LevelWarn, cfg, "bskg lookup failed (%s), retry in %s", cause, wait)
		return
	}
	c.state.success(it.purl, now)
}
