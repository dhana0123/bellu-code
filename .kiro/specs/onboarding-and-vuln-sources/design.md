# Design Document

## Overview

This feature adds first-run onboarding, a real Getting started card, and three automatically chosen vulnerability sources (`basic` OSV.dev, `hosted` Bellu Intel, `self_hosted` Own_Graph). It removes the `cve.bellu.dev` default and the "No CVE database installed" dead end.

Findings from the code read that shape the design:

1. **Vulnerability findings are produced by the Rust `bellu-scan` vuln engine, not by `internal/cvesource`.** `internal/scanners/belluscan` runs the binary. The engine (`bellu-scan/crates/bellu-scan-vuln`) already does Advisory_Cache (24 h TTL) → BSKG (`POST {bskg_url}/advisories/batch`, key in `Authorization`) → OSV (`querybatch`, `/v1/vulns/{id}`), with local range matching, CVSS scoring, KEV and EPSS. `cvesource` serves the UI's CVE lookup and detail views only.
2. **The engine's OSV path derives severity and CVSS** (`severity.rs`, `assess`). Requirement 12.5 forbids that for Basic findings. The engine's OSV fallback is also unconditional unless `--no-osv-fallback` is passed, which Requirement 8.4 needs for failed `hosted`/`self_hosted` lookups.
3. **Intel sign-in already stores the BSKG key** in vault entry `cve/bskg_api_key` and switches `cve.mode` (`cmd/bellu/intellogin.go`). "Valid Intel sign-in" therefore means `intellogin.Service.Status` reports `state=connected`.
4. `cveupdate.DefaultHost = "https://cve.bellu.dev"` is the only built-in mirror. `bskgcache.DefaultURL = https://graph.belluai.com` is the hosted graph URL.

### Decision: split by source, one resolver

| Source | Who looks up | Why |
|---|---|---|
| `basic` | New Go OSV client in `internal/vulnsource`. The Rust vuln engine is not run. | OSV `querybatch` with a version returns only vulnerabilities that affect it, so no range matching is needed. Go can omit severity by construction and owns cache, gaps and privacy. |
| `hosted`, `self_hosted` | Existing Rust vuln engine, configured by Go with the graph URL and key, `--no-osv-fallback`, and a source-specific cache directory. | BSKG records need the engine's range matching, CVSS, KEV and EPSS. Rewriting that in Go is out of scope. |

The Go `Resolver` is the single place that decides the source. The `VulnSource` interface has three implementations; `basic` implements lookups directly, the other two implement `Plan()` (engine parameters) because the engine does their lookups. The alternative, moving all lookups to Go, needs a Go port of range matching and is listed under Open Questions.

The Rust `bellu-scan` engine is unchanged. For `hosted`/`self_hosted`, Gaps are derived in Go from engine errors, and the engine's existing 24 h advisory cache is used as-is. The any-age offline cache (Requirements 11.3, 11.6) and the `fetched_at` age display apply to the `basic` source.

## Architecture

```mermaid
flowchart LR
  subgraph Web["web/packages/app"]
    Gate[SetupGate] --> Splash
    Gate --> Onb[OnboardingPage]
    Gate --> Router[Router + Shell]
    Router --> Card[GettingStarted card]
    Router --> Banner[BasicBanner / FindingCard]
  end
  Gate -- GET /api/setup/status --> Setup
  subgraph Server["bellu serve (internal/core/httpapi)"]
    Setup[setup.go] --> SS[(session.Store: setup_state)]
    Setup --> Res[vulnsource.Resolver]
    Own[vulnsource.go: own graph + gaps] --> Res
    Res --> Intel[intellogin.Service.Status]
    Res --> Cfg[(core config: vuln.*)]
    Res --> Vault[(credential store)]
  end
  subgraph Scan["internal/scanners/belluscan"]
    Coord[Coordinator] -- Plan --> Res
    Coord -- hosted/self_hosted --> Rust[bellu-scan vuln engine]
    Coord -- basic: SBOM packages --> Chk[vulnsource.Checker]
    Chk --> Cache[(vuln_lookup_cache)]
    Chk --> OSV[osv client -> api.osv.dev]
    Chk --> Gaps[(vuln_gap)]
  end
```

```mermaid
sequenceDiagram
  participant S as Scan job
  participant R as Resolver
  participant C as Checker
  participant O as OSV
  S->>R: Active()
  R-->>S: basic
  S->>S: run bellu-scan without vuln engine (SBOM packages)
  S->>C: Check(packages)
  C->>C: split: unsupported ecosystem, fresh cache, to query
  C->>O: POST /v1/querybatch (name, version, ecosystem only)
  O-->>C: ids per package
  C->>O: GET /v1/vulns/{id} (only ids not seen)
  C-->>S: findings, checked-clean, gaps
```

### Setup_Progress storage

New migration `internal/core/session/migrations/0018_setup_state.sql` in the global `bellu.db` (same file for all projects and clients, so Requirement 2.5 holds):

```sql
CREATE TABLE setup_state (
  id            INTEGER PRIMARY KEY CHECK (id = 1),
  intel_skipped INTEGER NOT NULL DEFAULT 0,
  finished_at   INTEGER,           -- epoch ms, NULL until Finish
  dismissed_at  INTEGER            -- epoch ms, NULL until dismissed
);
INSERT INTO setup_state (id) VALUES (1);
```

Only choices are stored. Step completion is derived on every read so it cannot drift:

- provider done: at least one provider with `has_credentials` (`Core.knownProviders`/`hasCredentials`).
- intel done: Intel `connected`, or Own_Graph configured (URL and key), or `intel_skipped`.
- project done: `project` table count > 0 (open projects, `time_closed IS NULL`).

### Own_Graph storage

- URL: core config key `vuln.graph_url` (new `Vuln` section next to `Intel` in `internal/core/config/config.go`; schema regenerated with `schemagen`).
- Key: credential store entry `vuln/own_graph_key` (same `credential.Store` the Intel vault uses). Never in config, never in a response.
- Online_Lookups_Setting: config key `vuln.online_lookups` (bool pointer, nil = on). The Settings toggle uses the existing `PATCH /api/config`. No new route.
- `cve.mirror_url` stays where it is (`internal/config/cve.go`, env `BELLU_CVE_MIRROR_URL`).

## Components and Interfaces

### Go: `internal/vulnsource` (new)

```go
type Kind string // "basic" | "hosted" | "self_hosted"
func (k Kind) Label() string // "Basic · OSV" | "Full · Hosted" | "Full · Self-hosted"

type Inputs struct {              // read fresh on every call
    IntelValid bool               // intellogin Status.State == connected
    GraphURL   string             // vuln.graph_url
    GraphKey   bool               // vault entry present and non-empty
}
func Resolve(in Inputs) Kind      // pure: IntelValid -> hosted; URL && key -> self_hosted; else basic

type Resolver struct{ /* func() Inputs, subscribers */ }
func (r *Resolver) Active(ctx) Active   // {Kind, Label}; applied to every lookup that starts after a change

type Package struct{ Ecosystem, Name, Version, Purl string }

type Plan struct {                // what a scan run does for the active source
    Kind    Kind
    Engine  *EngineParams         // hosted/self_hosted: BSKGURL, Key (func), NoOSVFallback=true, ServeStale=true, CacheKey=string(Kind)
    Checker *Checker              // basic only
}
type VulnSource interface {
    Kind() Kind
    Plan(ctx context.Context) (Plan, error)
}
```

Implementations: `basicSource` (Plan returns the Checker), `hostedSource` (URL `cve.bskg_url`, key `cve/bskg_api_key`), `selfHostedSource` (URL `vuln.graph_url`, key `vuln/own_graph_key`).

**Checker** (basic only):

```go
type Outcome struct {
    Source   Kind
    Findings []PackageFinding // advisory per package: ids, aliases, summary, fixed_versions, fetched_at, from_cache
    Clean    []Package        // checked, zero vulnerabilities
    Gaps     []Gap
}
func (c *Checker) Check(ctx, pkgs []Package) Outcome
```

Every input package ends in exactly one of `Findings`, `Clean`, `Gaps`.

Algorithm per package, with `online := config.vuln.online_lookups` and `now`:

1. Ecosystem not in the OSV table → `Gap{unsupported_ecosystem}`, no request.
2. Cache row for `(ecosystem,name,version,basic)` with `now - fetched_at < 24h` → answer from cache, no request.
3. `online == false` → cache row of any age if present, else `Gap{online_lookups_off}`.
4. Otherwise query OSV (below). On success, upsert the row and answer.
5. All 3 attempts failed → cache row of any age if present (answer carries `fetched_at`), else `Gap{timeout | connection_failure | osv_error}`. When the failure is a connect failure or timeout for every package of the run, the cause is reported as `network_unavailable` for uncached packages (Requirement 11.8).

**OSV client** (`internal/vulnsource/osv`, adds `internal/vulnsource` to the `httpAllowed` list in `internal/archtest`; this spec is the spec change that list asks for):

- `POST https://api.osv.dev/v1/querybatch`, body `{"queries":[{"package":{"name":…,"ecosystem":…},"version":…}]}`, at most 1000 queries per request, follow `next_page_token` by repeating the query with `page_token`.
- `GET /v1/vulns/{id}` once per distinct id of the run, for `summary`, `aliases`, `affected[].ranges[].events[].fixed`. Fixed versions are taken from `affected` entries whose `package.name`/`ecosystem` match the queried package.
- Per request: 10 s timeout, up to 2 retries (3 attempts) with 500 ms then 1 s delay, honouring context cancel. Response size capped (8 MiB). Redirects not followed. `User-Agent: bellu/<version>`.
- Request carries no other fields. No auth header. The client constructor takes no project, path or account argument, so the data cannot be passed in.
- Ecosystem table (pinned by a test against `osv_ecosystem` in `bellu-scan-vuln/src/engine.rs`): purl type `npm→npm`, `pypi→PyPI`, `cargo→crates.io`, `golang→Go`, `maven→Maven`, `nuget→NuGet`, `gem→RubyGems`, `composer→Packagist`, `hex→Hex`, `pub→Pub`. Anything else is unsupported.
- Mapping to a finding: `Severity=info`, `details.risk="unrated"`, `details.vuln_source="basic"`, no `cvss`, `cvss_vector`, `epss`, `kev`. OSV `severity` and `database_specific.severity` are dropped at decode time (the response struct has no such fields).

**Cache** (`internal/vulnsource/cache.go`, table in `bellu.db`, migration `0019_vuln_lookup.sql`):

```sql
CREATE TABLE vuln_lookup_cache (
  ecosystem  TEXT NOT NULL, name TEXT NOT NULL, version TEXT NOT NULL,
  source     TEXT NOT NULL CHECK (source IN ('basic','hosted','self_hosted')),
  fetched_at INTEGER NOT NULL,           -- epoch ms
  advisories TEXT NOT NULL,              -- JSON array, may be empty (checked clean)
  PRIMARY KEY (ecosystem, name, version, source)
);
CREATE TABLE vuln_gap (
  asset_id TEXT NOT NULL, purl TEXT NOT NULL, ecosystem TEXT NOT NULL, name TEXT NOT NULL,
  version TEXT NOT NULL, cause TEXT NOT NULL, source TEXT NOT NULL, observed_at INTEGER NOT NULL,
  PRIMARY KEY (asset_id, purl)
);
```

`internal/bskgcache` is not reused: it is a graph collector with a per-purl TTL and no version or source key. Cache rows are never deleted on a source change (Requirement 8.5). For `hosted`/`self_hosted` the same rules are applied by the engine's existing Advisory_Cache (24 h TTL, no any-age offline serving), in a cache directory keyed by source so an entry from another source is never served.

**Gaps.** `vuln_gap` rows for an asset are replaced at the end of each vuln run (basic: from `Outcome.Gaps`; engine sources: derived in Go: when the vuln engine reports a graph failure, every package in `report.Packages` without a vulnerability finding in that run becomes a Gap with the mapped cause `graph_unreachable|graph_unauthorized|graph_rate_limited|graph_timeout`; no Gaps when the engine succeeds). A gap is never a finding and never marks a package clean. The scan result still succeeds (Requirement 10.9) and the Sink gets one `ScannerError` warning: "N packages could not be checked".

Gap causes (wire values): `timeout`, `connection_failure`, `osv_error`, `unsupported_ecosystem`, `network_unavailable`, `online_lookups_off`, and for full sources `graph_unreachable`, `graph_unauthorized`, `graph_rate_limited`, `graph_timeout` (the `bskg` package causes).

### Scan pipeline integration

- `belluscan.Options` gains `VulnPlan func(ctx) vulnsource.Plan`. `Coordinator.run` calls it once per run.
  - `basic`: `vuln` is removed from the engine list, `BSKGURL` is empty, `DisableOSVFallback=true`. The SBOM engine must still run for `KindVulnerability` (verify in `EnginesForKinds`; add it if missing). The proxy allow-list (`sandbox.AllowList`) drops `api.osv.dev` because the child no longer needs it; the Go client is outside the sandbox.
  - `hosted`/`self_hosted`: `BSKGURL`/`BSKGKey` from the plan, `DisableOSVFallback=true`, source-specific cache home.
- `Adapter.applyReport` for `KindVulnerability`: when the plan is `basic`, call `Checker.Check(report.Packages)` and synthesize `belluscan.Finding` values (rule `vuln.advisory`, `details` as the engine writes them: `advisory_id`, `aliases`, `purl`, `installed_version`, `fixed_version`/`fixed_versions`) so `mapper.go`, `ResolveMissing` and the findings store are unchanged. Every finding, from either path, gets `details.vuln_source`. Basic findings also get `details.risk="unrated"` and `details.fetched_at`, `details.from_cache`.
- `findings.Severity` has no "unrated" value and adding one touches schema, filters and the generated client. Basic findings use `info` plus `details.risk="unrated"`, and the web hides severity for them (Requirement 12.4). See Open Questions.
- When the active source is `self_hosted`, the resolver also calls `cvesource.DB.SetBSKG` with a client for the Own_Graph, so CVE detail views read the same graph. On any source change it re-applies the matching client.

### Go: HTTP API (`internal/core/httpapi/setup.go`, `vulnsource.go`)

Declared with `declare(contract.Op{…})` in `init()`, like `intel.go`.

| Op ID | Route | Body → Response | Errors |
|---|---|---|---|
| `setup.status` | `GET /api/setup/status` | → `SetupStatus` | 503 |
| `setup.finish` | `POST /api/setup/finish` | → `SetupStatus` | 409 no provider connected, 500 `storage_failed` |
| `setup.intel.skip` | `POST /api/setup/intel/skip` | → `SetupStatus` | 500 |
| `setup.dismiss` | `POST /api/setup/dismiss` | → `SetupStatus` | 500 |
| `vuln.source` | `GET /api/vuln/source` | → `VulnSourceStatus` | |
| `vuln.graph.get` | `GET /api/vuln/graph` | → `OwnGraphState` | |
| `vuln.graph.test` | `POST /api/vuln/graph/test` | `OwnGraphInput` → `OwnGraphTest` | 400 `url_invalid` |
| `vuln.graph.save` | `PUT /api/vuln/graph` | `OwnGraphInput` → `OwnGraphState` | 400 (code in field), 500 `storage_failed` |
| `vuln.graph.remove` | `DELETE /api/vuln/graph` | → `OwnGraphState` | 500 |
| `vuln.gaps` | `GET /api/vuln/gaps?root=` | → `DataList[VulnGap]` | |

The web project picker already validates folders through `fs.dirs` and `project.create`, so step 3 needs no new route (Requirement 6.5 is that route's 400).

### Web (`web/packages/app/src`)

| File | Role |
|---|---|
| `setup/logic.ts` | Pure functions: `gate`, `progress`, `nextStep`, `finishEnabled`, `scanOnFinish`, `cardVisible`. |
| `setup/state.ts` | `createSetupState(api)`: load, 10 s timeout, Retry, 2 s poll while Onboarding or the card is shown, refetch after any action. |
| `setup/gate.tsx` | `SetupGate` wraps `<Router>` in `app.tsx`. States: loading (Splash), failed (error + Retry), onboarding, ready (children). |
| `setup/splash.tsx` | Logo mark only (`ui/src/brand/logo/bellucode.svg`), centred, theme background. |
| `setup/onboarding.tsx`, `setup/skip-warning.tsx` | Header (logo, "Build Secure Projects", subtitle), three steps, "N of 3", Finish, Skip warning with "Sign in" / "Skip anyway". |
| `settings/providers.tsx` | Extract the provider list into `ProvidersPanel`, used by the Settings page and step 1, so connection methods are identical. |
| `scanners/intel.ts`, `intel-banner.tsx` | Reused unchanged for step 2 and the card. Failure reasons already map to messages. |
| `setup/own-graph-dialog.tsx`, `own-graph-logic.ts` | URL (max 2048) and masked key (max 256), Test, Save, deploy-guide link. `saveEnabled` is true only when the last successful Test matches the current pair and nothing is in flight. |
| `projects/folder-browser.tsx` | Reused for step 3. |
| `shell/nav-sidebar.tsx` | `GettingStarted` reads `SetupState`; hidden when not loaded or all done; shows "N of 3" and the first unfinished step (provider → "Connect a provider", intel → "Sign in", project → "Open a project"). `AccountRow` shows the Intel email (`truncate`, `title`). |
| `scanners/source.ts`, `scanners/basic-banner.tsx` | Banner text, `sessionStorage` key `bellu.basicBanner.dismissed`, summary line "Sign in to Bellu Intel for full results." (always shown on basic). |
| `scanners/cve.ts`, `scanners/page.tsx` | `describeCve` no longer returns "No CVE database installed". On the Scanners page the CVE-warning slot shows the source label and the banner when the source is `basic`. |
| `findings/finding-card.tsx`, `finding-card-logic.ts` | Plain-language card (what, risk, fix), collapsed details, source label from `details.vuln_source`, `lowestFixed`, Fix via the existing `launchFix`. |
| `lib/cache-age.ts` | `formatAge(seconds)` → "Updated just now" / "Nm ago" / "Nh ago" / "Nd ago". |
| `settings/general.tsx` | Online lookups toggle via `config.update({vuln:{online_lookups}})`. |

Gate decision, in `setup/logic.ts`:

```
gate(state) = failed        if state == null (load failed or timed out)
            = onboarding    if providers == 0
            = onboarding    if !(finished || dismissed)
            = home          otherwise
```

Styling follows repo rules: theme tokens only, no `style=`, no hex. Interactive elements reuse `hover:bg-hover` with `transition-colors duration-120` (the class string the session dock and composer menus use, as in `HEADER_ICON` in `shell.tsx`). The client is created with an empty base URL, so a forwarded port works (Requirement 2.7); Intel popup failures fall back to the device flow already implemented.

### Config and CLI changes

- `cveupdate.New`: remove `DefaultHost`. With no `MirrorURL` and no `Host` it returns `ErrNoMirror`. `RunCLI` prints "no CVE mirror host is configured; set cve.mirror_url" and exits non-zero before any dial. An explicit `Config.Host` (flag) still works. Remove the URL from docs and tests that depend on it.
- `internal/config/cve.go`: comment on `MirrorURL` updated ("empty means no mirror").
- `web` `cveStatus` consumers keep working; the server's `/api/experimental/cve/status` is unchanged.

## Data Models

```go
type SetupStatus struct {
    Steps struct {
        Provider bool `json:"provider"`
        Intel    bool `json:"intel"`      // signed in, own graph, or skipped
        Project  bool `json:"project"`
    } `json:"steps"`
    Done           int    `json:"done"`            // 0..3, count of true steps
    Providers      int    `json:"providers"`       // connected providers
    Projects       int    `json:"projects"`
    Intel          struct {
        State   string `json:"state"`              // signed_out | connected | revoked
        Email   string `json:"email,omitempty"`
        Skipped bool   `json:"skipped"`
    } `json:"intel"`
    OwnGraph       bool   `json:"own_graph"`       // URL and key both stored
    Finished       bool   `json:"finished"`
    Dismissed      bool   `json:"dismissed"`
    Source         VulnSourceStatus `json:"source"`
    OnlineLookups  bool   `json:"online_lookups"`
}
type VulnSourceStatus struct {
    Kind  string `json:"kind"`   // basic | hosted | self_hosted
    Label string `json:"label"`  // "Basic · OSV" | "Full · Hosted" | "Full · Self-hosted"
}
type OwnGraphInput struct{ URL string `json:"url"`; Key string `json:"key"` }
type OwnGraphState struct{ Configured bool `json:"configured"`; URL string `json:"url,omitempty"` } // no key field
type OwnGraphTest struct {
    OK   bool   `json:"ok"`
    Code string `json:"code,omitempty"` // url_invalid | unreachable | timeout | key_rejected | incompatible_response
}
type VulnGap struct {
    Purl, Ecosystem, Name, Version, Cause, Source string
}
```

Own_Graph Test: validate URL first (`config.ValidateBSKGURL`, extended to `len ≤ 2048` and loopback via `net.IP.IsLoopback`, which covers `127.0.0.0/8` and `::1`), then `bskg.New(...).Search(ctx, "CVE", 1, "")` under a 10 s context. Mapping: `ValidationError` → `url_invalid`; `unreachable` → `unreachable`; `timeout` → `timeout`; `unauthorized` → `key_rejected`; a 2xx body that does not parse as the BSKG list shape → `incompatible_response`. `rate_limited` maps to `unreachable` (the graph answered but cannot serve now); this keeps exactly one of the five codes. Save re-runs the same check server-side (it does not trust the earlier Test), then writes the key to the vault and the URL to config; if the second write fails it restores the first and returns `storage_failed`, leaving old values. Remove deletes both with the same rollback. No response, log line or error includes the key (`config.Secret` wraps it in memory).

Finding details added for vulnerability findings: `vuln_source` (`basic|hosted|self_hosted`), `risk` (`unrated` for basic), `fixed_versions []string`, `fetched_at` (epoch ms), `from_cache` (bool).

## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system-essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*

Reflection merged: 8.1–8.3 into one resolver property; 8.5 and 9.6 into a sequence property; the cache criteria 10.1, 10.4, 10.7, 11.1–11.3, 11.6, 11.8, 11.9 into one cache model; 10.6, 10.9 and the gap parts into one partition property; 10.2 and 11.5 into one privacy property; 2.1–2.3 and 1.2 into one gate property; 3.2, 4.2, 4.6, 5.1, 5.7 and 7.1–7.6 into progress properties; 12.1–12.3 and 12.6 into one banner property.

### Property 1: Resolver precedence

*For any* combination of Intel validity, stored Own_Graph URL and stored Own_Graph key, `Resolve` returns `hosted` when Intel is valid, else `self_hosted` when both URL and key are non-empty, else `basic`; its label is the fixed label of that kind.

**Validates: Requirements 5.10, 8.1, 8.2, 8.3, 8.6**

### Property 2: Source follows state changes

*For any* sequence of Intel sign-in, sign-out, Own_Graph save and Own_Graph removal, the active source after each step equals `Resolve` of the current state, and no Lookup_Cache row is deleted by any step.

**Validates: Requirements 8.5, 9.6**

### Property 3: Outbound requests carry only package identity

*For any* set of packages and any scan context (paths, project names, account ids, environment), every request recorded by the OSV client contains only `package.name`, `package.ecosystem`, `version` per query (plus `page_token` or an advisory id path), and no recorded request body, URL or header contains the context strings; for `hosted` and `self_hosted` the engine parameters carry the URL and key only.

**Validates: Requirements 10.2, 11.5**

### Property 4: Cache model

*For any* sequence of lookups over generated packages, entry ages (including 24 h − 1 ms, 24 h, and older), network states (up, down) and Online_Lookups_Setting values, the Checker's answer equals a reference model: a fresh entry is served with no request; with the setting off or the network down an existing entry of any age is served with its `fetched_at`; with no entry the answer is a Gap (`online_lookups_off` or `network_unavailable`); a successful lookup (including zero vulnerabilities) replaces the entry for that key and source; a failed lookup never creates or changes an entry.

**Validates: Requirements 10.1, 10.4, 10.7, 11.1, 11.2, 11.3, 11.6, 11.8, 11.9**

### Property 5: Every package is accounted for, and gaps are never clean

*For any* set of packages and any per-package outcome (answered, empty, timeout, connection failure, OSV error, unsupported ecosystem, offline), each input package appears in exactly one of Findings, Clean and Gaps; a package with no answer and no cache entry is in Gaps with a cause and its package, version and ecosystem; Clean contains only packages with an answer.

**Validates: Requirements 10.6, 10.8, 10.9**

### Property 6: Unsupported ecosystems send nothing

*For any* package whose ecosystem is outside the OSV table, no request is made for it and its Gap cause is `unsupported_ecosystem`; *for any* supported purl type, the query ecosystem is the table value.

**Validates: Requirements 10.8**

### Property 7: Bounded retries

*For any* sequence of per-attempt outcomes for one request, the client makes at most 3 attempts, returns data from the first successful attempt, and reports unreachable only when all attempts failed.

**Validates: Requirements 10.5**

### Property 8: A failing full source never falls back to OSV

*For any* failure of the `hosted` or `self_hosted` graph (no connection, timeout, rejected key, non-success) reported by the engine, the Go side makes zero requests to `api.osv.dev`, passes `DisableOSVFallback=true`, and every package of the report without a vulnerability finding becomes a Gap carrying the source label and the mapped failure cause.

**Validates: Requirements 8.4**

### Property 9: Basic findings carry no severity data

*For any* OSV advisory record, including records with `severity`, `cvss`, `database_specific` and `ecosystem_specific` fields, the mapped finding has `risk="unrated"`, severity `info`, and no `cvss`, `cvss_vector`, `epss` or `kev` key.

**Validates: Requirements 12.5**

### Property 10: Own_Graph URL validation

*For any* URL string, validation accepts it only if it is `https`, or `http` on `localhost`, an address in `127.0.0.0/8`, or `::1`, and it is at most 2048 characters; a rejected URL yields `url_invalid` and the fake upstream records zero requests.

**Validates: Requirements 9.3**

### Property 11: Test result is exactly one code

*For any* upstream behaviour (refused connection, hang past 10 s, 401 or 403, 429, 5xx, 200 with an unparseable or wrong-shaped body, 200 with a valid body), the Test result is either success or exactly one of `url_invalid`, `unreachable`, `timeout`, `key_rejected`, `incompatible_response`, and nothing is stored.

**Validates: Requirements 9.2**

### Property 12: The Own_Graph key is never returned

*For any* key string and any sequence of Test, Save, Remove, get-state, status and gaps calls (including failing ones), no response body, error message or log line contains the key.

**Validates: Requirements 9.4**

### Property 13: Own_Graph storage is all-or-nothing

*For any* sequence of Save and Remove operations with a vault or config writer that fails at a generated point, the stored URL and key afterwards are either both the old pair or both the new pair (both absent after a successful Remove).

**Validates: Requirements 9.8**

### Property 14: Setup_Progress survives restart

*For any* sequence of skip-Intel, finish and dismiss calls, closing and reopening the database returns the same persisted state.

**Validates: Requirements 2.4**

### Property 15: Progress count and next step

*For any* combination of the three step flags, `done` equals the number of true flags, the check marks equal the flags, the label is `"{done} of 3"`, the next step is the first false flag in the order provider, Intel, project, and the card is visible exactly when status is loaded and `done < 3`.

**Validates: Requirements 3.2, 4.6, 5.7, 7.1, 7.2, 7.5, 7.6**

### Property 16: Gate decision

*For any* setup state or load failure, `gate` returns `failed` for a failed load, `onboarding` when no provider is connected regardless of finished or dismissed, `onboarding` when a provider is connected and neither finished nor dismissed, and `home` otherwise.

**Validates: Requirements 1.2, 2.1, 2.2, 2.3**

### Property 17: Finish and scan-on-finish rules

*For any* setup state, Finish is enabled exactly when a provider is connected (independent of Intel and project); *for any* project choice and "Scan it now" value, a scan starts after Finish exactly when a project is chosen and the box is checked.

**Validates: Requirements 4.2, 5.1, 6.3, 6.4**

### Property 18: Failed provider connection keeps non-secret input

*For any* set of connection fields with a secret flag per field, after a failed attempt every non-secret field keeps its value and every secret field is empty.

**Validates: Requirements 4.5**

### Property 19: Own_Graph dialog button state

*For any* sequence of edits, Tests and results, `saveEnabled` is true only when the last successful Test used the current URL and key and no Test is in progress; Test is disabled while a Test is in progress.

**Validates: Requirements 9.7, 9.9**

### Property 20: Basic banner visibility

*For any* active source, dismissal flag and page (Findings or Scanners), the banner is shown exactly when the source is `basic` and not dismissed; dismissal on one page applies to both; a new session storage starts undismissed; the summary line is shown exactly when the source is `basic`.

**Validates: Requirements 12.1, 12.2, 12.3, 12.6**

### Property 21: Basic finding view hides severity

*For any* finding with `vuln_source="basic"` and any details content, the Finding_Card view model shows the label "Basic" and risk "Unrated" and contains no severity level, CVSS or EPSS value.

**Validates: Requirements 12.4, 13.1**

### Property 22: Card text limits and details

*For any* description and risk-reason strings, the card shows at most 200 and 140 characters; the collapsed details contain only the CVE, CVSS and EPSS fields present in the finding, and are hidden until expanded.

**Validates: Requirements 13.1, 13.3**

### Property 23: Lowest fixed version above installed

*For any* installed version and list of fixed versions, `lowestFixed` returns the smallest listed version greater than the installed one, or none when no such version exists, in which case the card shows "No fix available yet" and no Fix button.

**Validates: Requirements 13.2, 13.5**

### Property 24: Card source label comes from the finding

*For any* finding source and any active source, the card label is the label of the finding's own `vuln_source`.

**Validates: Requirements 13.4**

### Property 25: Cache age text

*For any* age in seconds, `formatAge` returns "Updated just now" below 60 s, "Updated Nm ago" for 1–59 min, "Updated Nh ago" for 1–23 h and "Updated Nd ago" from 24 h, with the number rounded down.

**Validates: Requirements 11.4**

## Error Handling

| Case | Behaviour |
|---|---|
| Setup status fails or exceeds 10 s | Gate shows error + Retry; stored state is not written (reads never write). |
| `setup.finish` with no provider | 409 `conflict`; page stays, error shown, Finish stays enabled for retry. |
| `setup.finish` storage error | 500 `storage_failed`; page stays with "setup could not be saved". |
| Intel popup blocked / `callback_unreachable` | Existing device-code flow (`intel.ts`). |
| Intel flow fails, cancelled, expired | Step 2 stays incomplete; message from `describeIntelFailure`; all three controls stay enabled. |
| Folder missing or not a directory | `project.create` 400; step 3 stays incomplete, prior project unchanged. |
| Scan-now fails to start | Stay on Home, toast "scan did not start", project stays open. |
| OSV failure | 3 attempts, then cache, then Gap. Scan result kept. |
| Full source failure | Cache, then Gap with source label and cause. No OSV request. |
| Own_Graph Test failure | Dialog shows a fixed sentence per code; Save disabled; inputs kept. |
| Own_Graph storage failure | `storage_failed`; old pair kept; dialog says the change was not saved. |
| `cve update` with no mirror | Exit non-zero, message names `cve.mirror_url`, no request, installed DB and cache untouched. |
| Untrusted OSV response | Size capped, strict struct decode, id pattern checked (`^[A-Za-z0-9._:-]{1,128}$`) before use in a URL; bad response counts as `osv_error`. |

## Testing Strategy

**Property-based tests** use `pgregory.net/rapid` for Go and `fast-check` for the web, at least 100 iterations each, one test per property. Each test carries a comment: `Feature: onboarding-and-vuln-sources, Property N: <title>`. Go fakes: an `http.RoundTripper` that records requests per host and scripts outcomes, a fake clock, a fake vault/config writer with injectable failures, and a temp SQLite file for the store and cache. Web fakes: fake `SetupApi`, fake `sessionStorage`, fake timers.

Property mapping: 1–2 resolver; 3–8 checker, OSV client and engine-parameter tests; 9 mapper; 10–13 Own_Graph service; 14 session store; 15–19, 22–25 web `logic.ts`/card/dialog functions; 20 banner logic; 21 card view model.

**Example and integration tests**: Splash content; error view and Retry; header text and order; skip warning buttons; Intel popup and device flow in onboarding (reuse `intel.test.ts` fakes); `GettingStarted` snapshots per step; Settings toggle text; `setup.*` and `vuln.*` HTTP tests with two clients against one server (Requirement 2.5); `cveupdate` no-mirror CLI test with a transport that fails on any request; archtest allow-list; Go tests for Gap derivation from engine errors.

**Guard tests (smoke)**: grep for `style=` and hex literals in new or modified TSX/CSS; grep that no source or build file references the old Bellu Code checkout; grep that "No CVE database installed" and `cve.bellu.dev` occur nowhere in `web/` or non-test Go code; CI runs `go run ./tools/openapigen` then `go run ./tools/clientgen` and fails on a `git diff` under `web/packages/client/src/gen`; `go run ./tools/namecheck`.

**Contract tooling steps** (for the tasks list): add Ops via `declare`, regenerate `internal/server/routes` with `go test ./internal/server/routes -run TestGenerate -update`, run `openapigen` and `clientgen`, add thin wrappers in `web/packages/client/src/scans.ts`-style hand-written bindings only where the generated operations are not enough; never edit `gen/` by hand. Add `internal/vulnsource` to the `httpAllowed` map in `internal/archtest/archtest_test.go` with the reason "OSV.dev lookups".

## Open Questions and Risks

1. **Hosted lookups depend on BSKG key registration.** Intel login stores a key in `cve/bskg_api_key`, but if production keeps `BSKG_ALLOW_KEY_REGISTRATION` off, hosted lookups answer `key_rejected` and every package becomes a Gap. Needs confirmation with the Intel/Graph side before release.
2. **Engine unchanged.** Full-source cache age and any-age offline serving are best effort (see Scope note in requirements).
3. **Two cache stores.** `bellu.db` for `basic`, the Advisory_Cache for full sources. Behaviour is specified once and tested on both sides, but "Lookup_Cache" is not one table.
4. **Severity "unrated".** `info` plus `details.risk` avoids a schema change but Basic findings will count as `info` in severity summaries and filters. Adding a real `unrated` severity is cleaner and touches schema, filters and the generated client.
5. **OSV limits and size.** OSV batch limit is 1000 queries; large monorepos need chunking (done) and may hit rate limits, which count as `osv_error` Gaps. Paging and `/v1/vulns/{id}` fan-out are bounded per run by distinct ids.
6. **Fixed-version ordering.** `lowestFixed` needs a version comparator on the web. A generic dotted-numeric comparator with a string fallback is wrong for some PyPI and Maven versions; the server could send fixed versions pre-sorted per ecosystem instead.
7. **Provider "connected".** Defined as `has_credentials`. A local model server needing no key does not count, so a user with only a local model still sees onboarding.
8. **Splash "existing loader look".** I did not find a loader component in `web/packages`; the Splash uses the Bellu logo asset in `ui/src/brand/logo` until the intended asset is named.
9. **Intel popup on remote hosts.** The loopback redirect fails on a forwarded port; the device flow is the fallback, as designed in `bellu-intel-login`.
10. **`cve.mirror_url` is env-only** (`BELLU_CVE_MIRROR_URL`) in `internal/config/cve.go`, unlike the new JSON `vuln.*` keys. Moving it is out of scope.
