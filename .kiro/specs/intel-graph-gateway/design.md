# Design Document

Language: Go (all three repos; the Engine stays Rust and unchanged). Properties below use `pgregory.net/rapid` in Bellu Graph (already in its `go.mod`) and `testing/quick`-style or `rapid` generators in the other repos, whichever each repo already uses (check `internal/oauth/prop_*_test.go` in bellu-intel and `*_property_test.go` in bellu-code-next).

## Overview

```
Bellu Code ──Bearer bat_…──▶ Intel /graph/* ──Bearer <Server_Key>──▶ graph.belluai.com
 (daemon)                    (api-server)                             POST /v1/advisories/batch
bellu-scan engine ─ same token, spawned by the daemon ─▶ Intel /graph/advisories/batch ─▶ (forwarded)

self-hosted: bellu-scan engine ──Bearer <own key>──▶ <graph_url>/advisories/batch   (Own_Graph, direct)
```

Findings from reading the code:

- **Engine path.** The Engine builds `{url}/advisories/batch` (`bskg_endpoint` in `bellu-scan-vuln/src/client.rs`) with `url` trimmed of trailing `/`, and sends `POST` with `Authorization: Bearer <key>`. It adds nothing else to the base URL. Bellu Code passes the plan URL unchanged in `BELLU_SCAN_BSKG_URL` (`internal/scanners/sandbox/env.go`). The Engine's tests use `https://bskg.test/v1`, so a user may append `/v1`. The path the Engine requests is therefore `/advisories/batch` for a base URL such as `https://host` or `https://intel.belluai.com/graph`, and `/v1/advisories/batch` for a base URL ending in `/v1`.
- The Go client (`internal/bskg/client.go`) builds `{base}/v1/vulnerabilities…`, `/v1/weaknesses/{cwe}`, `/v1/packages/{escaped purl}`, `/v1/graph/neighborhood`, and sends `Authorization: Bearer <key>`.
- With base `<intel>/graph`, the Go client calls `/graph/v1/…` and the Engine calls `/graph/advisories/batch`. The Gateway therefore accepts both `/graph/v1/…` and `/graph/advisories/batch`. With a self-hosted base URL such as `https://graph.example.org`, the Go client calls `/v1/…` and the Engine calls `/advisories/batch`. Graph therefore serves the batch route at both `/v1/advisories/batch` and `/advisories/batch`.
- **Decision (replaces the earlier choice that Intel answers the batch call itself):** Bellu Graph gets a native batch route that serves the Engine's contract; Intel only forwards it. Self-hosted users get full results directly. Intel's fan-out handler, its cache and its field-mapping table are dropped.
- Intel already has `internal/bskg.Client` (GET only, key in header, no redirects) and `internal/graphapi` (error mapping for the Console). The Gateway reuses the client (adds a POST/forward method) and the mapping rules.
- `oauth.Store.GrantForToken` finds a token's Grant but ignores `kind`, expiry and revocation, so it cannot authenticate requests. A new store method is needed.

## Architecture

### Bellu Graph

Repository: `/home/ubuntu/Bellu-security-knowelege-graph`.

How Graph serves its routes today (read from the code):

- `internal/api/server.go`: `Server.Handle("GET /packages/{purl}", h)` registers a route under `/v1` behind `Server.protect` (API-key `Authenticator`, per-key `KeyRateLimiter`, `keyInURL` check, `pending` migration check). `HandleFromPhase(2, …)` makes a route answer 404 below a schema phase. `Server.Routes()` lists registered routes and `internal/api/openapi_test.go` requires each one in `api/openapi.yaml`.
- `internal/api/entities.go`: `Routes(s, q, cursorSecret)` registers the entity routes on an `Entities{s, q, secret}`; `q` is a `queryFunc` that runs a constant Cypher string with bound parameters (`runRead`, read transactions only). `GET /packages/{purl}` is `Entities.pkg` in `internal/api/security.go`: it canonicalises the purl with `resolve.Package` (`internal/resolve/resolve_ext.go`, strips version, qualifiers and subpath, lowercases npm names, rejects unsupported types), runs `cypherPackageByPurl` and `cypherPackageVulns`, and answers `{package, vulnerabilities[{cveID, publishedDate, v3baseScore}], …}` with at most `maxLinked` (100) rows.
- `internal/api/queries.go`: every Cypher statement is a constant listed in `allQueries`; the read-only lint test scans that list. `cypherVulnerabilityPackages` reads `(v:Vulnerability)-[r:AFFECTS_PACKAGE]->(p:Package)` with `r.introduced`, `r.fixed`, `r.lastAffected`, `r.affectedRanges` and skips relationships with `r.removed`.
- `internal/api/lists.go`: `cursorPayload`, `encodeCursor` and `decodeCursor` sign paging cursors with HMAC-SHA256 (`cursorSecret`).
- `cmd/bskg/serve.go`: builds `api.Config` (`QueryTimeout` from `BSKG_QUERY_TIMEOUT`, default 10 s, in `internal/config/config.go`), `api.NewKeyRateLimiter(cfg.APIRateLimit)` (default 120 per key per minute) and calls `api.Routes`.
- Property names on the stored data: `Vulnerability` has `cveID`, `aliases`, `description` (NVD), `publishedDate`, `v3baseScore`, `v3vectorString` (not `v3vector`), `v3baseSeverity`, `kev` (set by `internal/source/kev`), `epssScore`, `epssPercentile` (`internal/source/epss`), `rejected`, and advisory fields `ghsaSummary`, `ghsaSeverity`, `ghsaCvssScore`, `ghsaCvssVector`, `ghsaWithdrawn`, `osvSummary`, `osvSeverity`, `osvWithdrawn`. `Package` has `purl`, `ecosystem`, `name`. `AFFECTS_PACKAGE` has `introduced`, `fixed` (several fixed versions joined with `, `), `lastAffected`, `affectedRanges` (strings such as `>= 1.0, < 2.0`; written by `internal/source/ghsa/normalize.go` and `internal/source/osv/normalize.go`) and `removed`.

#### Batch route flow

**Flow** (`Entities.batch`):
1. Parse and validate the body (above). Authentication, rate limit (one request per batch) and the key-in-URL check come from `protect`.
2. For each query compute a lookup key with `resolve.Package` (strips version, qualifiers, subpath). A new helper in `internal/resolve/resolve_ext.go`, `PackageTypeUnsupported(err error) bool`, tells an unsupported ecosystem apart from a malformed purl. Unsupported type gives a `not_covered` result, a malformed purl gives an `error` result. If a query has a `page_token`, decode it with `decodeCursor` (`cursorPayload.ID` = last `cveID` returned, `FilterHash` = hash of the lookup key); an invalid token gives an `error` result.
3. Dedupe the lookup keys (each with its `after` cveID) and split them into chunks of 100. Run the chunks one after another, each as one read query through `e.q`, under a context whose deadline is the batch time budget (`Config.BatchTimeout`, default 15 s, `BSKG_BATCH_TIMEOUT` in `internal/config/config.go`, wired in `cmd/bskg/serve.go`). Each chunk query uses the context's remaining time and the per-query timeout, whichever is shorter.
4. A chunk that fails marks its purls `error`; chunks not started when the budget ends mark their purls `error`. If every chunk fails, answer with `WriteGraphError` (504, 503 or 500) instead of a 200.
5. Group the rows per lookup key, build the records, apply the paging limits and answer 200 with one result per query in input order. Duplicate queries repeat the same result. A key with no `Package` node and a key with a `Package` that has no matching vulnerabilities both give `ok` with an empty list.

**Bulk query** (constant `cypherAdvisoriesByPackages`, listed in `allQueries`, bound parameters only):
```
UNWIND $items AS it
MATCH (p:Package {purl: it.purl})
CALL {
  WITH p, it
  MATCH (v:Vulnerability)-[r:AFFECTS_PACKAGE]->(p)
  WHERE coalesce(r.removed, false) = false AND coalesce(v.rejected, false) = false
    AND v.cveID > it.after
  RETURN v, r ORDER BY v.cveID ASC LIMIT $limit
}
RETURN it.purl AS purl, p.ecosystem AS ecosystem, p.name AS name,
  v.cveID AS cveID, v.aliases AS aliases, v.description AS description,
  v.ghsaSummary AS ghsaSummary, v.osvSummary AS osvSummary,
  v.v3baseScore AS v3baseScore, v.v3vectorString AS v3vectorString, v.ghsaCvssVector AS ghsaCvssVector,
  v.kev AS kev, v.epssScore AS epssScore, v.epssPercentile AS epssPercentile,
  v.ghsaWithdrawn AS ghsaWithdrawn, v.osvWithdrawn AS osvWithdrawn,
  r.introduced AS introduced, r.fixed AS fixed, r.lastAffected AS lastAffected, r.affectedRanges AS affectedRanges
```
It selects named properties, not `properties(v)`, to bound row size. `$limit` is the per-result page size plus one (501), so the handler knows whether a next page exists. The cypher text is checked by the read-only lint test and its parameters are exercised by the integration test in `internal/graph`'s existing harness (skipped without Neo4j, like `readonly_integration_test.go`). A second constant is not needed.

**Paging.** A result carries at most 500 advisories. When the chunk query returns 501 rows for a key, the result keeps the first 500 and `next_page_token = encodeCursor({ID: last cveID, FilterHash: hash(key)})`. A query that carries that token resumes with `it.after = ID`. A response holds at most 10 000 advisories in total (about 10 MiB at 1 KiB per record, below the Engine's 32 MiB response limit); a result that does not fit gets the advisories that fit plus a token, or `ok` with a token and no advisories when none fit. Tokens older than 24 hours are rejected by `decodeCursor` and give an `error` result.

**Limits and time.** Request body 2 MiB, 1000 queries, 500 advisories per result, 10 000 per response, 15 s batch budget (below the Engine's 20 s request timeout and Intel's 60 s forward timeout).

**Logging.** `Server.logged` already logs key name, method, path, status and duration. The batch handler adds no purls or tokens to the log.

**Self-hosted.** A user who runs a Graph build with this route and sets `vuln.graph_url` to the Graph base URL gets full results directly: the Engine posts `{graph_url}/advisories/batch` with the user's own key. No Intel account is involved. `README.md` and `docs/operations.md` of the Graph repository say so, and `docs/api-shapes.md` documents the request and response.

### bellu-intel

New package `internal/gateway`, mounted in `cmd/api-server/main.go` as `mux.Handle("/graph/", gw)` (no session cookie; bearer only). `deploy/Caddyfile` gains `handle /graph/* { reverse_proxy api-server:8080 }` before the console fallback.

#### Request order
Request order in `ServeHTTP`: path hygiene (400) → bearer parse and `AccessGrant` (401, fixed body, no detail) → allow-list match (404) → rate limit per `UserID` (429) → body cap with `http.MaxBytesReader` 2 MiB (413) → `Forward` → map response → `Usage.Add` (only for forwarded requests; `queries` is the batch size for `advisories_batch`, 0 otherwise). Auth runs before the allow-list so unauthenticated callers cannot probe routes.

Upstream request: fresh `http.Request`, headers set only to `Accept: application/json`, `User-Agent: bellu-intel-gateway`, `Content-Type: application/json` (POST), and `Authorization: Bearer <Server_Key>`. Nothing is copied from the client request. Redirects are not followed. Response: copy status, body, and `Content-Type` forced to `application/json`, `Cache-Control: no-store`, `Retry-After` on 429. Upstream 400, 404 and 413 bodies pass through; 401/403 become 502 `graph_auth_failed`; 429 stays 429; 504 stays 504; other 5xx and transport errors become 503 `graph_unavailable`. Error bodies use the existing `{"error":{"code","message"}}` shape.

Rate limit: `GRAPH_RATE_PER_MINUTE` (default 300), fixed one-minute window per `UserID` using `oauth.Limiter`.

#### OAuth changes

- Token and store shapes are listed under Data Models.

#### Configuration

Reuses `BSKG_BASE_URL` and the `BSKG_API_KEY` secret already passed to `api-server` (`docker-compose.yml`). New optional env: `GRAPH_RATE_PER_MINUTE`. If Graph is not configured, `/graph/*` answers 503 `graph_not_configured` after authentication.

### bellu-code-next

- **`internal/intellogin`**: `Tokens` no longer carries `APIKey`/`BaseURL`; `finish` stores `intel/access_token` (new `EntryAccessToken`) together with the refresh token and account record, and no longer calls `ApplyKey`. `Options.ApplyKey`/`ClearKey` become one `OnChange func(ctx)` (refresh caches after connect, disconnect, revoke). New `Service.AccessToken(ctx) string` (empty when not connected). `Connection.KeyLast4` now holds the last four characters of the access token, so the wire shape `Status` stays the same and the generated client needs no change.
- **`verify`** (hourly refresh) stores the rotated refresh token and the new access token. `invalid_grant` marks revoked.
- **Migration of existing installs**: `Status` checks for the access token. A stored Connection with no `intel/access_token` calls `store.Clear`, revokes the old refresh token at Intel (best effort, 5 s), sets `revoked = true`, and returns `StateRevoked`. The UI already maps this to `REVOKED_MESSAGE` ("…Sign in again."). The old `cve/bskg_api_key` entry that Intel sign-in wrote is deleted at the same time when its URL setting is the hosted default. No other state is touched.
- **`Disconnect`** revokes the **refresh token** at Intel (`/oauth/revoke` revokes the whole Grant, so the access token dies too), then deletes all three entries.
- **Hosted target**: one function `hostedTarget(intel) (url, key string)` in `cmd/bellu` returns `(strings.TrimRight(intel.url,"/")+"/graph", svc.AccessToken())` while state is connected, else empty. It feeds three consumers: `vulnsource.Resolver.HostedURL/HostedKey` (scan plan for the Engine), the CVE detail client (`cveClientSel.setHosted` builds `bskg.New` from it on every change), and the cache collector (`bskgcache.Config`). `bskgkey.Manager.Ensure` no longer self-registers against Graph, and `bskg.Register` is deleted (the key routes of `internal/api/cve` for Register stay only for Own_Graph, or are removed if they have no other caller; check before deleting).
- **Defaults**: `DefaultBSKGURL` and `bskgcache.DefaultURL` (`https://graph.belluai.com`) are removed as hosted defaults. Regenerate `api/openapi.json` and `schema/config.schema.json` with the generators, then regenerate `web/packages/client/src/gen` (`go run ./tools/openapigen`, `go run ./tools/clientgen`). Never hand-edit `gen`.
- **401 handling**: the hosted `bskg.Client` maps 401 to `CauseUnauthorized` (already exists). A new callback `OnUnauthorized` on the hosted target calls `Service.MarkRevoked`, which clears the entries and sets `revoked`.
- **Not changed**: the Rust engine, Own_Graph path (`vuln.graph_url` + `vuln/own_graph_key`), `internal/seek/bskg` (env-configured `BELLU_BSKG_URL`; it needs `/v1/status` and `/v1/weaknesses/{id}/vulnerabilities`, which the Gateway does not forward, so it stays for self-hosted use only).
- The sandbox proxy allow-list (`sandbox.AllowList(bskgURL, …)`) already derives the host from the plan URL, so it permits `intel.belluai.com` and not `graph.belluai.com` with no code change.

## Components and Interfaces

### Batch route handler (Graph)

New file `internal/api/advisories.go` (handler, request parsing, record mapping) and two new constants in `internal/api/queries.go`. Registration in `Routes` (`entities.go`): `s.Handle("POST /advisories/batch", e.batch)` and, for clients whose base URL has no `/v1`, a new `Server.HandleUnversioned("POST /advisories/batch", e.batch)` in `server.go` that registers the same handler without the `/v1` prefix, behind the same `protect`. The handler itself checks `e.s.maxPhase(ctx) >= 2` and otherwise calls `s.notFound`, because `HandleFromPhase` only wraps versioned routes. Both routes are documented in `api/openapi.yaml` (paths `/v1/advisories/batch` and `/advisories/batch`) so `TestOpenAPIMatchesRoutes` stays green; the unversioned path is documented as an alias.

### Allow_List

| Method | Gateway path (after `/graph`) | Upstream path | Query params kept | Route id |
|---|---|---|---|---|
| POST | `/advisories/batch`, `/v1/advisories/batch` | `/v1/advisories/batch` | none | `advisories_batch` |
| GET | `/v1/vulnerabilities` | same | `q publishedFrom publishedTo cvssV3Min cvssV3Max exploitability kev epssMin epssMax ecosystem cwe includeRejected limit cursor` | `vuln_search` |
| GET | `/v1/vulnerabilities/{id}` | same | none | `vuln_get` |
| GET | `/v1/weaknesses/{id}` | same | none | `weakness_get` |
| GET | `/v1/packages/{purl}` | same (purl kept escaped) | none | `package_get` |
| GET | `/v1/graph/neighborhood` | same | `type id depth limit nodeTypes relTypes` (also `relTypes` as Bellu Code sends it) | `neighborhood` |
| GET | `/v1/sources` | same | none | `sources` |

Segment rules: `{id}` matches `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`; `{purl}` is one escaped segment of at most 1024 bytes that starts `pkg%3A` or `pkg:`; parameter values are at most 512 bytes. Matching uses `r.URL.EscapedPath()` so `%2F` inside a purl does not split segments.

### Components

```go
// internal/oauth: new on Store (PgStore, MemStore)
type AccessInfo struct{ GrantID, UserID string }
// AccessGrant returns the Grant of an unexpired access token whose Grant is not revoked, else ErrNotFound.
AccessGrant(ctx context.Context, hash []byte, now time.Time) (AccessInfo, error)

// internal/bskg: new forward method; Get stays as is
func (c *Client) Forward(ctx context.Context, method, escapedPath string, q url.Values, body []byte) (*Response, error)

// internal/gateway
type Authenticator interface{ Authenticate(ctx context.Context, bearer string) (oauth.AccessInfo, error) }
type Limiter interface{ Allow(key string) (bool, time.Duration) }   // oauth.Limiter fits
type Usage interface{ Add(userID, routeID string, requests, queries int, now time.Time) }  // buffered, flushed every 30 s
type Gateway struct{ /* auth, up, limiter, usage, logger */ }
func New(a Authenticator, up Upstream, l Limiter, u Usage, lg *slog.Logger) *Gateway
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request)
```

### Batch forwarding
`advisories_batch` is a normal Allow_List route. The handler reads the body (2 MiB cap), forwards it unchanged with `Forward(ctx, "POST", "/v1/advisories/batch", nil, body)` and a 60 s timeout, and returns the upstream status and body through the standard mapping. It does not parse, cache, reshape or validate the batch; Graph does. The one thing it reads from the body is `len(queries)`, with a tolerant decode into `struct{ Queries []json.RawMessage }`; a body that does not decode counts 0 queries and is still forwarded (Graph answers 400). The upstream response cap of 32 MiB equals the Engine's `MAX_RESPONSE_BYTES`; Graph's own limit of 10 000 advisories per response keeps normal responses near 10 MiB, so the cap is enough for 1000 results. A batch is one request for the rate limit.

## Data Models

### Batch request and response

**Request:** `{"queries":[{"purl":"pkg:npm/lodash@4.17.15"},{"purl":"…","page_token":"…"}]}`, read with `http.MaxBytesReader` at 2 MiB (413 `payload_too_large`). Malformed JSON, missing `queries`, or a query without a non-empty string `purl` of at most 1024 bytes gives 400 `bad_request`. More than 1000 queries gives 413 `too_many_purls`. An empty `queries` array answers 200 with an empty `results` array.

**Response:** HTTP 200 and (the `graph` envelope that `WriteJSON` adds is ignored by the Engine's decoder)
```json
{"schema":1,"results":[{"purl":"<same string as the query>","status":"ok|not_covered|error",
  "advisories":[{"id":"CVE-…","aliases":["GHSA-…"],"summary":"…",
    "severity":[{"type":"CVSS_V3","score":"CVSS:3.1/…"}],
    "affected":[{"package":{"ecosystem":"npm","name":"lodash"},
      "ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"4.17.21"}]}]}],
    "bskg":{"cvss":{"score":9.8,"vector":"CVSS:3.1/…"},"kev":true,"epss":{"score":0.5,"percentile":0.9}}}],
  "next_page_token":null}]}
```
The Engine (`bskg_round`, `BskgResponse`, `BskgResult`, `Record::validate`) rejects the whole response unless `schema` is 1, `results` has exactly one entry per query, and each entry's `purl` equals the query purl at the same index. It also rejects a result with more than 500 advisories, an empty `id`, a range `type` other than `SEMVER`, `ECOSYSTEM` or `GIT`, a range event without exactly one non-empty field, `cvss.score` outside 0 to 10, `epss` values outside 0 to 1, and a `next_page_token` that is empty, longer than 4096 bytes or holds control characters. `status: ok` resolves the purl (an empty list means no advisories); `error` and `not_covered` leave the purl unresolved.

### Record field mapping

**Field mapping** (Graph data to Engine `Record`):

| Engine field | Source | Default when absent |
|---|---|---|
| `id` | `cveID` | row skipped if empty |
| `aliases` | `aliases` (strings) | `[]` |
| `summary` | `description`, else `ghsaSummary`, else `osvSummary`, cut to 500 characters | `""` |
| `severity` | `[{"type":"CVSS_V3","score":v3vectorString}]` when the vector starts `CVSS:3`; else the same with `ghsaCvssVector` | `[]` |
| `withdrawn` | `ghsaWithdrawn` or `osvWithdrawn` as RFC 3339 | omitted |
| `bskg.cvss.score` / `vector` | `v3baseScore` (dropped if outside 0 to 10) / `v3vectorString` | omitted |
| `bskg.kev` | `kev`, only when the property exists (a stored `false` is emitted as `false`) | omitted |
| `bskg.epss.score` / `percentile` | `epssScore` / `epssPercentile` (dropped if outside 0 to 1) | omitted |
| `affected[0].package` | `ecosystem`, `name` of the `Package`. Live data: `ecosystem` is the OSV name (`npm`, `Maven`, `RubyGems`, `PyPI`), not the purl type; `name` is `group:artifact` for Maven | purl type and name from the lookup key |
| `affected[0].ranges` | one `ECOSYSTEM` range per parsed `affectedRanges` entry; events `introduced` (`"0"` when the entry has no lower bound), then `fixed` (`< x`) or `last_affected` (`<= x`); `= x` gives `introduced x` and `last_affected x` as two events of one range | scalar `introduced`, `fixed`, `lastAffected` when no entry parses and `fixed` holds a single version; otherwise a single range with `introduced "0"` (all versions) |

Each event holds one field (the Engine's rule). Live data: `affectedRanges` entries look like `< 4.17.12`, `>= 2.13.0, < 2.15.0`, `<= 1.2.1.2-jre17`, `= 6.3.2.1` (a space after the operator); `kev` exists only on KEV vulnerabilities (`true`, never stored as `false`); the scalar `introduced` is `"0"` when there is no lower bound. `affectedRanges` entries are parsed with the same grammar as `derive` in `internal/source/ghsa/normalize.go` (`>=`, `<`, `<=`, `=`, comma separated); `derive` ignores `<`, so the batch mapper has its own parser (`parseAffectedRange` in `internal/api/advisories.go`) with the same operators plus `<`. An entry with an unknown operator is skipped. Fields with no source (`database_specific`, `bskg.cpe_matches`) are omitted.

### graph_usage table

Usage: migration `0004_graph_usage` creates `graph_usage(user_id uuid references users on delete cascade, day date, route text, requests bigint not null default 0, queries bigint not null default 0, primary key (user_id, day, route))`. `Usage` keeps counts in memory and upserts (`requests = requests + $n`, `queries = queries + $q`) every 30 s and on shutdown. A MemStore variant backs tests. The `queries` column is for later billing and has no other reader.

### Token and store types

- `tokenResponse` drops `BSKGAPIKey` and `BSKGBaseURL`; `ExpiresIn` becomes `omitempty`.
- `firstIssue` no longer calls `issuer.Issue`. `Grant.KeyName/KeyLast4` are written empty (columns stay; no migration). `KeyIssuer`, `BSKGIssuer`, `FakeIssuer`, `revokeKey`, `releaseKey`, `RetryRevocations` and `oauth.Config.BSKGBaseURL` are removed; `oauth.New` loses the issuer parameter. `registerOAuth` no longer needs `BSKG_BASE_URL` to mount the OAuth routes.
- `mintTokens` stores the access token with `Expires = NoExpiry` (`9999-12-31T00:00:00Z`); the refresh token keeps `RefreshTTL`. `Sweep` therefore never deletes access tokens; `RevokeGrant` does.
- `RotateRefresh` (Pg and Mem), in the same transaction, sets `expires_at = least(expires_at, now + 10 min)` on the Grant's existing access tokens before inserting the new pair. This keeps one long-lived access token per Grant and gives in-flight scans a grace period. The refresh response still returns `access_token` because older Bellu Code builds require it.
- `AccessGrant` (Pg): `SELECT g.id::text, g.user_id::text FROM oauth_tokens t JOIN oauth_grants g ON g.id = t.grant_id WHERE t.token_hash = $1 AND t.kind = 'access' AND t.expires_at > $2 AND g.revoked_at IS NULL`.

## Error Handling

| Situation | Answer | Bellu Code effect |
|---|---|---|
| Missing/unknown/revoked token (Gateway) | 401 `unauthorized` | state `revoked`, "Sign in again" |
| Not in Allow_List (Gateway) | 404 | none |
| Over rate (Gateway or Graph) | 429 + `Retry-After` | existing backoff (`CauseRateLimited`) |
| Body > 2 MiB (Gateway or Graph) | 413 | none |
| Graph auth failure (Gateway) | 502 `graph_auth_failed` | gap `unreachable` |
| Graph down (Gateway) | 503 `graph_unavailable` | gap `unreachable` |
| Batch > 1000 queries (Graph) | 413 `too_many_purls` | none |
| Malformed batch body (Graph) | 400 `bad_request` | none |
| Unsupported ecosystem in a batch | 200, that result `not_covered` | that purl is a gap |
| One purl or chunk fails inside a batch | 200, those results `error` | those purls are a gap, the rest resolve |
| Every chunk of a batch fails (Graph) | 504, 503 or 500 | gap `unreachable` |
| Batch route on a Graph below schema phase 2 | 404 | gap `unreachable` |

## Rollout and migration

1. Deploy the Graph build with the Batch_Route (`/opt/bskg`, `docker compose up -d --build bskg-api bskg-worker`) and verify it with the server key. Nothing else changes yet: the route is new and old clients do not call it.
2. Deploy Intel (Gateway, token changes, migration 0004). Old Bellu Code builds keep working: their stored per-install Graph keys still work directly (registration is still on), and their refresh calls still get an `access_token`. New sign-ins from old builds fail with "bad response" because they require `bskg_api_key`; this lasts until the new Bellu Code ships.
3. Release Bellu Code. Existing installs show "Sign in again" on the next status read; hosted lookups fall back to the basic source until then.
4. Turn Graph registration off and revoke the test key. Per-install keys already handed out stay valid at Graph; revoking them is out of scope.

## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system. Properties are the bridge between human-readable specifications and machine-verifiable guarantees.*

### Property 1: Gateway authentication

For any request to `/graph/*` and any token state (valid, revoked, unknown, malformed, missing header, non-Bearer scheme), the Gateway answers 401 and makes zero upstream calls unless the token belongs to an unrevoked Grant; for a valid token it makes exactly one upstream call.

**Validates: Requirements 1.1, 1.2, 1.5**

### Property 2: Credentials sent upstream

For any allow-listed request carrying arbitrary client `Authorization`, `Cookie` and `X-Forwarded-*` headers, the upstream request has exactly one `Authorization` header equal to `Bearer <Server_Key>`, and no client header value appears anywhere in the upstream request.

**Validates: Requirements 1.1, 1.3**

### Property 3: Allow-list

For any method and path, the Gateway makes an upstream call if and only if the pair matches the Allow_List; the upstream path is the table's upstream path, and every upstream query key is in the route's kept set.

**Validates: Requirements 2.1, 2.2, 2.3**

### Property 4: Path hygiene

For any path containing dot segments, `%2e`, an encoded slash outside `{purl}`, or `%00`, the Gateway answers 400 and makes no upstream call.

**Validates: Requirements 2.5**

### Property 5: Rate limit

For any Account and any sequence of N requests inside one window with limit L, exactly min(N, L) are forwarded and the rest get 429 with a positive `Retry-After`; requests of another Account are unaffected. A batch request counts as one request whatever its number of queries.

**Validates: Requirements 3.1, 10.3**

### Property 6: Usage counting

For any sequence of forwarded and rejected requests, the stored request count for (Account, day, route) equals the number of forwarded requests for that triple after a flush, and for `advisories_batch` the stored query count equals the sum of the `queries` array lengths of the forwarded bodies (0 for a body without a `queries` array).

**Validates: Requirements 3.2, 10.4, 10.5**

### Property 7: Server key never leaks

For any upstream response (any status, any body and headers, including ones that echo the key) and any request (including batch requests), the Server_Key string appears in no client response byte, no response header, and no captured log line.

**Validates: Requirements 4.1, 4.2, 4.3, 4.4, 4.5**

### Property 8: Upstream status mapping

For any upstream status, the Gateway answer status follows the mapping (2xx→same, 400/404/413→same, 401/403→502, 429→429, 504→504, other 5xx and transport error→503).

**Validates: Requirements 4.1, 4.2, 4.3, 10.2**

### Property 9: Token issue and revocation round trip

For any completed sign-in, the response has no `bskg_api_key`/`bskg_base_url`, the access token authenticates through `AccessGrant`, and after revocation (or refresh-reuse detection) the same token no longer authenticates. After a refresh rotation, the Grant has exactly one access token with no expiry and earlier ones expire within 10 minutes.

**Validates: Requirements 5.1, 5.2, 5.3, 5.4, 1.5**

### Property 10: Hosted plan target

For any Intel URL and access token, while connected the Hosted_Plan URL equals `<intel.url>/graph` (no double slash) and its key equals the stored token; for any configuration (including defaults and any `cve.bskg_url`/`bskg.url` value left at its old default) no Hosted_Plan, CVE detail client or cache collector URL has host `graph.belluai.com`.

**Validates: Requirements 6.2, 6.3, 6.4**

### Property 11: Legacy connection migration

For any stored Connection with no `intel/access_token`, the first `Status` returns `revoked`, leaves the Intel vault entries empty, and the resolved source is not Hosted_Source; for any Connection with an access token, `Status` is unchanged.

**Validates: Requirements 7.1, 7.2**

### Property 12: Disconnect clears hosted access

For any connected state, after `Disconnect` the three Intel entries are absent, the revoke call was made with the refresh token, and the resolver returns a source other than hosted. Own_Graph resolution is unchanged by connect and disconnect when Intel is not connected.

**Validates: Requirements 6.5, 6.6**

### Property 13: Batch result shape (Graph)

For any list of 0 to 1000 queries (valid, unsupported-ecosystem, malformed and duplicate purls, with and without a page token) and any store state (package found, package absent, chunk failure), the response has `schema` 1 and exactly one result per query in input order with the same `purl` string; absent packages are `ok` with no advisories, unsupported ecosystems are `not_covered`, malformed purls and failed chunks are `error`; every advisory passes the Engine's validation rules; and the JSON decodes with no unknown fields into the Engine's field set and re-encodes to an equivalent document.

**Validates: Requirements 9.1, 9.7, 9.8, 9.9, 9.13, 9.14, 9.16**

### Property 14: Version independence and bulk reads (Graph)

For any package and any two versions, the batch results for the two versioned purls hold the same advisories; and for any batch of N queries the handler runs at most ceil(N / 100) store queries.

**Validates: Requirements 9.6, 9.11**

### Property 15: Page continuation (Graph)

For any package with any number of advisories, following `next_page_token` as `page_token` until it is null returns every advisory exactly once, in `cveID` order, with at most 500 per result and at most 10 000 per response.

**Validates: Requirements 9.15**

## Testing Strategy

- Property tests (at least 100 iterations each): 1 to 12 in bellu-intel and bellu-code-next, 13 to 15 in the Graph repository (`internal/api`, `pgregory.net/rapid`, fake `queryFunc`, no Neo4j). Tag format: `Feature: intel-graph-gateway, Property N: <title>`.
- Gateway tests use `httptest` for the upstream and a recording `Upstream` fake; the Server_Key is a random string per run so leak checks search for it.
- Intel batch forwarding test (example test, not a property): a POST to `/graph/advisories/batch` and to `/graph/v1/advisories/batch` reaches the fake upstream as `POST /v1/advisories/batch` with the body byte for byte, and the upstream status and body (200 with a sample body, 400, 404, 413) come back unchanged; the usage row gets 1 request and the number of queries.
- Graph engine-compat test (Go, `internal/api/advisories_compat_test.go`): decodes the batch response into structs using the exact JSON field names of `BskgResponse`/`BskgResult`/`Record` (`schema`, `results[].purl|status|advisories|next_page_token`, `id`, `aliases`, `summary`, `severity[].type|score`, `withdrawn`, `affected[].package.ecosystem|name`, `ranges[].type`, `events[].introduced|fixed|last_affected|limit`, `bskg.cvss|kev|epss`) with `DisallowUnknownFields` (the `graph` envelope key is read into an ignored field), from a fixture in `testdata/` built on the `advisory()` and `bskg_all_ok` helpers in `bellu-scan/crates/bellu-scan-vuln/src/client_tests.rs`, and checks the Engine's validation rules (one event field, range type, score bounds, result count and order, token length and characters).
- Graph unit tests: 401 without key, 400 for malformed bodies, 413 at 1001 queries and at 2 MiB + 1, 404 below schema phase 2, both route paths answer, an empty `queries` array, batch counted once by the rate limiter, `TestOpenAPIMatchesRoutes` with the two new paths, the read-only lint with the new Cypher constant, and an integration test of the bulk query against Neo4j (skipped without a database).
- Intel unit tests: 413 at 2 MiB + 1, 502 at 32 MiB + 1, timeouts, redirect not followed, 503 `graph_not_configured`, Caddyfile contains `handle /graph/*`, migration 0004 up and down with the `queries` column (Pg test skipped without a database).
- Bellu Code: `go run ./tools/namecheck` stays green; generators run clean (`git diff --exit-code` on `web/packages/client/src/gen` after regeneration).
