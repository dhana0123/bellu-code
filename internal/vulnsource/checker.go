package vulnsource

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/dhana0123/bellu-code/internal/vulnsource/osv"
)

// Gap causes (wire values) produced by the basic source.
const (
	GapTimeout            = "timeout"
	GapConnectionFailure  = "connection_failure"
	GapOSVError           = "osv_error"
	GapUnsupportedEcosys  = "unsupported_ecosystem"
	GapNetworkUnavailable = "network_unavailable"
	GapOnlineLookupsOff   = "online_lookups_off"
	// Causes of the full sources, derived from a failed vuln engine.
	GapGraphUnreachable  = "graph_unreachable"
	GapGraphUnauthorized = "graph_unauthorized"
	GapGraphRateLimited  = "graph_rate_limited"
	GapGraphTimeout      = "graph_timeout"
	SeverityInfo         = "info"
	RiskUnrated          = "unrated"
	VulnSourceBasic      = "basic"
	CacheFreshFor        = 24 * time.Hour
	cacheSourceBasic     = string(KindBasic)
)

// Advisory is the part of an OSV record the basic source keeps. It is also the
// element type of the cached advisories JSON array.
type Advisory struct {
	ID            string   `json:"id"`
	Aliases       []string `json:"aliases"`
	Summary       string   `json:"summary"`
	FixedVersions []string `json:"fixed_versions"`
}

// PackageFinding is one advisory that affects one package.
type PackageFinding struct {
	Package   Package
	Advisory  Advisory
	Severity  string // always SeverityInfo
	FetchedAt time.Time
	FromCache bool
}

// Gap is a package that could not be checked.
type Gap struct {
	Package Package
	Cause   string
}

// Outcome is the result of one Check. Every input package is in exactly one of
// Findings (at least one entry), Clean or Gaps.
type Outcome struct {
	Source   Kind
	Findings []PackageFinding
	Clean    []Package
	Gaps     []Gap
}

// OSVClient is the subset of *osv.Client the Checker uses.
type OSVClient interface {
	QueryBatch(ctx context.Context, qs []osv.Query) ([]osv.QueryResult, error)
	GetVulns(ctx context.Context, ids []string) (map[string]osv.Vuln, map[string]error, error)
}

// CacheStore is the subset of *Cache the Checker uses.
type CacheStore interface {
	Get(ctx context.Context, ecosystem, name, version, source string) (CacheEntry, bool, error)
	Upsert(ctx context.Context, e CacheEntry) error
}

// CheckerDeps are the injectable dependencies of a Checker.
type CheckerDeps struct {
	OSV    OSVClient
	Cache  CacheStore
	Now    func() time.Time // default time.Now
	Online func() bool      // config vuln.online_lookups, read per Check; default true
}

// Checker answers basic-source lookups through OSV.
type Checker struct{ d CheckerDeps }

// NewChecker builds a Checker.
func NewChecker(d CheckerDeps) *Checker {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Online == nil {
		d.Online = func() bool { return true }
	}
	return &Checker{d: d}
}

// NewFinding maps an advisory to a finding: severity info, no severity data.
func NewFinding(p Package, a Advisory, fetchedAt time.Time, fromCache bool) PackageFinding {
	return PackageFinding{Package: p, Advisory: a, Severity: SeverityInfo, FetchedAt: fetchedAt, FromCache: fromCache}
}

// Details returns the finding details map. It never contains cvss,
// cvss_vector, epss, kev or any other severity key.
func (f PackageFinding) Details() map[string]any {
	aliases := f.Advisory.Aliases
	if aliases == nil {
		aliases = []string{}
	}
	fixed := f.Advisory.FixedVersions
	if fixed == nil {
		fixed = []string{}
	}
	return map[string]any{
		"advisory_id":       f.Advisory.ID,
		"aliases":           aliases,
		"summary":           f.Advisory.Summary,
		"purl":              f.Package.Purl,
		"installed_version": f.Package.Version,
		"fixed_versions":    fixed,
		"vuln_source":       VulnSourceBasic,
		"risk":              RiskUnrated,
		"fetched_at":        f.FetchedAt.UTC().Format(time.RFC3339),
		"from_cache":        f.FromCache,
	}
}

type key struct{ eco, name, version string }

type answer struct {
	advs      []Advisory
	fetchedAt time.Time
	fromCache bool
	cause     string // non-empty: gap
}

// Check looks up every package. It never returns an error: failures become
// Gaps (or stale cache answers).
func (c *Checker) Check(ctx context.Context, pkgs []Package) Outcome {
	out := Outcome{Source: KindBasic}
	now := c.d.Now()
	online := c.d.Online()

	answers := map[key]answer{} // resolved without a request
	var toQuery []key
	queued := map[key]bool{}
	stale := map[key]answer{} // any-age cache rows
	resolved := make([]*answer, len(pkgs))
	keys := make([]key, len(pkgs))

	for i, p := range pkgs {
		eco, ok := osv.Ecosystem(p.Ecosystem)
		if !ok {
			resolved[i] = &answer{cause: GapUnsupportedEcosys}
			continue
		}
		k := key{eco, p.Name, p.Version}
		keys[i] = k
		if a, ok := answers[k]; ok {
			resolved[i] = &a
			continue
		}
		if queued[k] {
			continue
		}
		entry, have := c.cached(ctx, k)
		if have {
			a := answer{advs: entry.advs, fetchedAt: entry.at, fromCache: true}
			stale[k] = a
			if now.Sub(entry.at) < CacheFreshFor {
				answers[k] = a
				resolved[i] = &a
				continue
			}
		}
		if !online {
			a := answer{cause: GapOnlineLookupsOff}
			if have {
				a = stale[k]
			}
			answers[k] = a
			resolved[i] = &a
			continue
		}
		queued[k] = true
		toQuery = append(toQuery, k)
	}

	fresh, failed := c.query(ctx, toQuery, now)
	netDown := len(toQuery) > 0 && len(failed) == len(toQuery)
	for _, cause := range failed {
		if cause != GapTimeout && cause != GapConnectionFailure {
			netDown = false
		}
	}
	for _, k := range toQuery {
		if a, ok := fresh[k]; ok {
			answers[k] = a
		} else if s, ok := stale[k]; ok {
			answers[k] = s
		} else if netDown {
			answers[k] = answer{cause: GapNetworkUnavailable}
		} else {
			answers[k] = answer{cause: failed[k]}
		}
	}

	for i, p := range pkgs {
		a := resolved[i]
		if a == nil {
			v := answers[keys[i]]
			a = &v
		}
		switch {
		case a.cause != "":
			out.Gaps = append(out.Gaps, Gap{Package: p, Cause: a.cause})
		case len(a.advs) == 0:
			out.Clean = append(out.Clean, p)
		default:
			for _, adv := range a.advs {
				out.Findings = append(out.Findings, NewFinding(p, adv, a.fetchedAt, a.fromCache))
			}
		}
	}
	return out
}

type cachedRow struct {
	advs []Advisory
	at   time.Time
}

func (c *Checker) cached(ctx context.Context, k key) (cachedRow, bool) {
	if c.d.Cache == nil {
		return cachedRow{}, false
	}
	e, ok, err := c.d.Cache.Get(ctx, k.eco, k.name, k.version, cacheSourceBasic)
	if err != nil || !ok {
		return cachedRow{}, false
	}
	var advs []Advisory
	if err := json.Unmarshal(e.Advisories, &advs); err != nil {
		return cachedRow{}, false
	}
	return cachedRow{advs: advs, at: time.UnixMilli(e.FetchedAt)}, true
}

// query asks OSV about the keys. It returns answers for the successes and a
// cause for each failure.
func (c *Checker) query(ctx context.Context, ks []key, now time.Time) (map[key]answer, map[key]string) {
	ok := map[key]answer{}
	failed := map[key]string{}
	if len(ks) == 0 {
		return ok, failed
	}
	failAll := func(err error) {
		for _, k := range ks {
			if _, done := ok[k]; !done {
				failed[k] = causeOf(err)
			}
		}
	}
	qs := make([]osv.Query, len(ks))
	for i, k := range ks {
		qs[i] = osv.Query{Name: k.name, Ecosystem: k.eco, Version: k.version}
	}
	res, err := c.d.OSV.QueryBatch(ctx, qs)
	if err != nil || len(res) != len(ks) {
		if err == nil {
			err = &osv.Error{Cause: osv.CauseOSVError, Err: errors.New("short batch result")}
		}
		failAll(err)
		return ok, failed
	}
	var ids []string
	seen := map[string]bool{}
	for i, r := range res {
		if r.Err != nil {
			failed[ks[i]] = causeOf(r.Err)
			continue
		}
		for _, id := range r.IDs {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	var vulns map[string]osv.Vuln
	var verrs map[string]error
	if len(ids) > 0 {
		var gerr error
		vulns, verrs, gerr = c.d.OSV.GetVulns(ctx, ids)
		if gerr != nil {
			for i, r := range res {
				if r.Err == nil {
					failed[ks[i]] = causeOf(gerr)
				}
			}
			return ok, failed
		}
	}
	for i, r := range res {
		k := ks[i]
		if r.Err != nil {
			continue
		}
		var advs []Advisory
		var verr error
		for _, id := range r.IDs {
			if e, bad := verrs[id]; bad {
				verr = e
				break
			}
			v, have := vulns[id]
			if !have {
				verr = &osv.Error{Cause: osv.CauseOSVError, Err: errors.New("missing vulnerability record")}
				break
			}
			advs = append(advs, Advisory{
				ID:            id,
				Aliases:       nonNil(v.Aliases),
				Summary:       v.Summary,
				FixedVersions: nonNil(v.FixedVersions(k.eco, k.name)),
			})
		}
		if verr != nil {
			failed[k] = causeOf(verr)
			continue
		}
		sort.Slice(advs, func(a, b int) bool { return advs[a].ID < advs[b].ID })
		if advs == nil {
			advs = []Advisory{}
		}
		a := answer{advs: advs, fetchedAt: now}
		if c.d.Cache != nil {
			if raw, merr := json.Marshal(advs); merr == nil {
				// A cache write failure does not change the answer.
				_ = c.d.Cache.Upsert(ctx, CacheEntry{
					Ecosystem: k.eco, Name: k.name, Version: k.version,
					Source: cacheSourceBasic, FetchedAt: now.UnixMilli(), Advisories: raw,
				})
			}
		}
		ok[k] = a
	}
	return ok, failed
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func causeOf(err error) string {
	var oe *osv.Error
	if errors.As(err, &oe) {
		switch oe.Cause {
		case osv.CauseTimeout:
			return GapTimeout
		case osv.CauseConnection:
			return GapConnectionFailure
		}
		return GapOSVError
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return GapTimeout
	}
	if errors.Is(err, context.Canceled) {
		return GapConnectionFailure
	}
	return GapOSVError
}
