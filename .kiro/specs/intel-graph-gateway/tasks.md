# Implementation Plan: Intel Graph Gateway

## Overview

Bellu Graph gets a native batch route that serves the Engine's batch contract. Intel gets a `/graph/*` gateway that forwards allow-listed requests, including the batch call, to Graph with its private key, and stops issuing per-install Graph keys. Bellu Code then uses `<intel.url>/graph` with the stored Intel access token for the hosted source. Tasks 1 and 2 are in `/home/ubuntu/Bellu-security-knowelege-graph`, tasks 3 to 6 in `/home/ubuntu/bellu-intel`, tasks 7 to 9 in `/home/ubuntu/bellu-code-next`, tasks 10 to 13 are rollout steps in that order. The Rust engine is not changed. Never hand-edit `web/packages/client/src/gen`.

## Tasks

- [ ] 1. Graph: native batch route (Bellu-security-knowelege-graph)
  - [x] 1.1 Add the bulk store query and the record mapper
    - `internal/api/queries.go`: constant `cypherAdvisoriesByPackages` (UNWIND of `{purl, after}` items, `AFFECTS_PACKAGE` subquery ordered by `cveID` with a keyset and `LIMIT $limit`, named properties only) added to `allQueries`
    - New `internal/api/advisories.go`: row grouping, the field mapping table of the design (`description`/`ghsaSummary`/`osvSummary`, `v3vectorString`/`ghsaCvssVector`, `kev`, `epssScore`/`epssPercentile`, `affectedRanges` parsing to events), 500 per result and 10 000 per response limits, signed `next_page_token` with `encodeCursor`/`decodeCursor`
    - `internal/resolve/resolve_ext.go`: add `PackageTypeUnsupported(err error) bool` so an unsupported ecosystem (`not_covered`) differs from a malformed purl (`error`)
    - Reuse or share the `derive` range grammar of `internal/source/ghsa/normalize.go`
    - Confirm the property names and the `affectedRanges` string format against live data (`GET /v1/vulnerabilities/CVE-2019-10744`, `GET /v1/packages/pkg%3Anpm%2Flodash`) and fix the mapping table in the design if they differ
    - _Requirements: 9.6, 9.7, 9.8, 9.11, 9.13, 9.14, 9.15_
  - [x] 1.2 Implement the handler and register the routes
    - `internal/api/advisories.go`: `Entities.batch` (2 MiB body cap, 400/413 validation, chunks of 100 under the batch time budget, per-chunk `error`, all-chunks-fail through `WriteGraphError`, schema phase 2 check, one result per query in order)
    - `internal/api/server.go`: add `Server.HandleUnversioned`; `internal/api/entities.go`: register `POST /advisories/batch` with `Handle` and `HandleUnversioned`
    - `Config.BatchTimeout` (default 15 s) from new `BSKG_BATCH_TIMEOUT` in `internal/config/config.go`, wired in `cmd/bskg/serve.go`
    - `api/openapi.yaml`: both paths with request and response schemas and error responses
    - _Requirements: 9.1, 9.2, 9.3, 9.4, 9.5, 9.9, 9.10, 9.12, 9.17, 9.18_
  - [x] 1.3 Document the route for self-hosters
    - `docs/api-shapes.md`: request, response, status values, limits, paging; `README.md` and `docs/operations.md`: a self-hosted Graph with this build serves the Engine directly (`vuln.graph_url` = Graph base URL, key from `bskg apikey create`), and `BSKG_BATCH_TIMEOUT`
    - _Requirements: 9.18_
  - [x] 1.4 Write property test for the batch result shape
    - **Property 13: Batch result shape (Graph)**
    - **Validates: Requirements 9.1, 9.7, 9.8, 9.9, 9.13, 9.14, 9.16**
  - [x] 1.5 Write property test for version independence and bulk reads
    - **Property 14: Version independence and bulk reads (Graph)**
    - **Validates: Requirements 9.6, 9.11**
  - [x] 1.6 Write property test for page continuation
    - **Property 15: Page continuation (Graph)**
    - **Validates: Requirements 9.15**
  - [x] 1.7 Write the engine-compat test
    - `internal/api/advisories_compat_test.go` and a fixture in `testdata/`: decode the batch response with the Rust client's field names and `DisallowUnknownFields`, from a fixture based on `advisory()` and `bskg_all_ok` in `bellu-scan/crates/bellu-scan-vuln/src/client_tests.rs`; assert the Engine's validation rules
    - _Requirements: 9.16_
  - [ ]* 1.8 Write unit tests for the route
    - 401 without key, 400 malformed bodies, 413 at 1001 queries and at 2 MiB + 1, 404 below phase 2, both paths answer, empty `queries`, one rate-limit hit per batch, invalid and expired page token, integration test of the bulk query (skipped without Neo4j); `TestOpenAPIMatchesRoutes` and the read-only lint pass
    - _Requirements: 9.2, 9.3, 9.4, 9.5, 9.12, 9.17_

- [x] 2. Checkpoint - Graph
  - Run `go vet ./... && go test ./...` in `/home/ubuntu/Bellu-security-knowelege-graph`. Ensure all tests pass, ask the user if questions arise.

- [x] 3. Intel OAuth: one long-lived access token, no Graph key (bellu-intel)
  - [x] 3.1 Add token lookup to the store
    - Add `AccessInfo` and `Store.AccessGrant(ctx, hash, now)` in `internal/oauth/store.go`, implemented in `pgstore.go` and `memstore.go` (unexpired `access` token, Grant not revoked, else `ErrNotFound`)
    - In both `RotateRefresh` implementations, cap the Grant's existing access tokens at `now + 10 minutes` before inserting the new pair
    - _Requirements: 1.5, 5.3, 5.4_
  - [x] 3.2 Remove per-install key issuing from the token flow
    - `token.go`: drop `BSKGAPIKey`/`BSKGBaseURL`, `omitempty` on `ExpiresIn`, store the access token with `NoExpiry` (`9999-12-31`), remove `issuer.Issue`, `revokeKey`, `releaseKey`
    - Delete `issuer.go`, `RetryRevocations` and its ticker in `maintain.go`, `oauth.Config.BSKGBaseURL`; change `oauth.New` to take no issuer; update `registerOAuth` in `cmd/api-server/main.go` so OAuth mounts without `BSKG_BASE_URL`
    - Update existing oauth tests that build an issuer or read `bskg_api_key`
    - _Requirements: 5.1, 5.2, 5.3_
  - [x] 3.3 Write property test for token issue, revoke and rotation
    - **Property 9: Token issue and revocation round trip**
    - **Validates: Requirements 5.1, 5.2, 5.3, 5.4, 1.5**

- [x] 4. Intel gateway (bellu-intel)
  - [x] 4.1 Add a forward method to the Graph client
    - `internal/bskg/client.go`: `Forward(ctx, method, escapedPath, q, body)` with POST support, no redirects, 32 MiB response cap, key only in the `Authorization` header, errors without the key
    - _Requirements: 1.1, 2.4, 3.4, 4.4, 10.1, 10.6_
  - [x] 4.2 Implement the gateway handler
    - New `internal/gateway`: Allow_List table from the design (`advisories_batch` is a normal POST route to `/v1/advisories/batch`, no batch handler, no cache), path hygiene (400), bearer auth through `oauth.Store.AccessGrant` (401 fixed body), allow-list (404), per-Account `oauth.Limiter` (429 + `Retry-After`, `GRAPH_RATE_PER_MINUTE` default 300, a batch is one request), 2 MiB body cap (413), 10 s / 60 s timeouts, upstream status mapping (2xx, 400, 404, 413 pass through), response headers, log fields limited to ids, route, status, duration
    - For `advisories_batch`, count `len(queries)` with a tolerant decode (0 when the body has no `queries` array) and pass it to `Usage.Add`
    - _Requirements: 1.1, 1.2, 1.3, 1.4, 2.1, 2.2, 2.3, 2.4, 2.5, 3.1, 3.3, 3.5, 4.1, 4.2, 4.3, 4.4, 4.5, 10.1, 10.2, 10.3, 10.4, 10.5_
  - [x] 4.3 Add usage counting and migration 0004
    - `migrations/0004_graph_usage.up.sql` and `.down.sql` creating `graph_usage` with `requests` and `queries` columns; `Usage.Add(userID, routeID, requests, queries, now)`; buffered `Usage` with 30 s flush and flush on shutdown, Pg and in-memory variants
    - _Requirements: 3.2, 10.4_
  - [x] 4.4 Wire the gateway and the edge route
    - `cmd/api-server/main.go`: `mux.Handle("/graph/", gw)` (bearer only, outside `sessions.Require`), flush usage on shutdown
    - `deploy/Caddyfile`: `handle /graph/* { reverse_proxy api-server:8080 }` before the console fallback; add `GRAPH_RATE_PER_MINUTE` pass-through in `docker-compose.yml` if set
    - _Requirements: 8.1, 3.1_

- [ ] 5. Gateway tests (bellu-intel)
  - [x] 5.1 Write property test for gateway authentication
    - **Property 1: Gateway authentication**
    - **Validates: Requirements 1.1, 1.2, 1.5**
  - [x] 5.2 Write property test for credentials sent upstream
    - **Property 2: Credentials sent upstream**
    - **Validates: Requirements 1.1, 1.3**
  - [x] 5.3 Write property test for the allow-list
    - **Property 3: Allow-list**
    - **Validates: Requirements 2.1, 2.2, 2.3**
  - [x] 5.4 Write property test for path hygiene
    - **Property 4: Path hygiene**
    - **Validates: Requirements 2.5**
  - [x] 5.5 Write property test for the rate limit
    - **Property 5: Rate limit**
    - **Validates: Requirements 3.1, 10.3**
  - [ ]* 5.6 Write property test for usage counting
    - **Property 6: Usage counting**
    - **Validates: Requirements 3.2, 10.4, 10.5**
  - [x] 5.7 Write property test that the server key never leaks
    - **Property 7: Server key never leaks**
    - **Validates: Requirements 4.1, 4.2, 4.3, 4.4, 4.5**
  - [x] 5.8 Write property test for upstream status mapping
    - **Property 8: Upstream status mapping**
    - **Validates: Requirements 4.1, 4.2, 4.3, 10.2**
  - [x] 5.9 Write the batch forwarding test
    - `internal/gateway/batch_forward_test.go`: POST to `/graph/advisories/batch` and `/graph/v1/advisories/batch` reaches the fake upstream as `POST /v1/advisories/batch` with the body byte for byte; upstream 200, 400, 404 and 413 come back with status and body unchanged; one usage request and the `queries` count are recorded
    - _Requirements: 10.1, 10.2, 10.4, 10.5_
  - [ ]* 5.10 Write unit tests for limits and edge
    - 413 at 2 MiB + 1, 502 at 32 MiB + 1, timeouts, redirect not followed, 503 `graph_not_configured`, Caddyfile contains `handle /graph/*`, migration 0004 up and down with the `queries` column (Pg test skipped without a database)
    - _Requirements: 2.4, 3.3, 3.4, 3.5, 8.1_

- [x] 6. Checkpoint - Intel
  - Run `go vet ./... && go test ./...` in `/home/ubuntu/bellu-intel`. Ensure all tests pass, ask the user if questions arise.

- [x] 7. Bellu Code: sign-in stores one token (bellu-code-next)
  - [x] 7.1 Change the Intel login service
    - `internal/intellogin`: `Tokens` without `APIKey`/`BaseURL`; `finish` saves `intel/access_token` with the refresh token and account (`Connection.KeyLast4` = last four of the access token); `Options.ApplyKey`/`ClearKey` replaced by `OnChange`; `Service.AccessToken(ctx)`; `Service.MarkRevoked(ctx)`; `verify` stores the rotated access token
    - Legacy migration in `Status`: Connection without access token clears entries, revokes the old refresh token best effort, returns `revoked`
    - `Disconnect` revokes the refresh token, deletes the three entries
    - Update `cmd/bellu/intellogin.go` (`intelBridge`) and `internal/intellogin/intellogintest/server.go` to the new token response
    - _Requirements: 6.1, 6.5, 7.1, 7.2_
  - [x] 7.2 Write property test for legacy connection migration
    - **Property 11: Legacy connection migration**
    - **Validates: Requirements 7.1, 7.2**
  - [x] 7.3 Update intellogin unit tests
    - Rework `service_test.go`, `flows_test.go`, `client_test.go`, `disconnect_property_test.go` for the new response; add a test that a 401 from a hosted lookup calls `MarkRevoked`
    - _Requirements: 6.1, 6.5, 7.3_

- [x] 8. Bellu Code: hosted source uses the gateway
  - [x] 8.1 Build the hosted target and wire its consumers
    - `cmd/bellu`: `hostedTarget` returns `<intel.url>/graph` and `Service.AccessToken()` while connected; use it for `vulnsource.Resolver.HostedURL/HostedKey`, the CVE detail client (`cveClientSel.setHosted`) and the `bskgcache` collector; call `MarkRevoked` on `CauseUnauthorized`
    - Remove `bskgkey.Manager.Ensure` self-registration and `bskg.Register`; keep the key routes only if Own_Graph still uses them; remove the hosted default `https://graph.belluai.com` from `internal/core/config/defaults.go` and `internal/bskgcache/collector.go`
    - _Requirements: 6.2, 6.3, 6.4, 6.5, 6.6, 7.3_
  - [x] 8.2 Regenerate contracts and check names
    - Run `go run ./tools/openapigen`, `go run ./tools/clientgen`, regenerate `schema/config.schema.json`, then `go run ./tools/namecheck`; commit only generated output, no hand edits under `web/packages/client/src/gen`
    - _Requirements: 6.3_
  - [x] 8.3 Write property test for the hosted plan target
    - **Property 10: Hosted plan target**
    - **Validates: Requirements 6.2, 6.3, 6.4**
  - [ ]* 8.4 Write property test for disconnect and Own_Graph
    - **Property 12: Disconnect clears hosted access**
    - **Validates: Requirements 6.5, 6.6**

- [x] 9. Checkpoint - Bellu Code
  - Run `go vet ./... && go test ./... && go run ./tools/namecheck`, then `cd web && pnpm run clientgen && pnpm test` if the web tests reference `keyLast4`. Ensure all tests pass, ask the user if questions arise.

- [x] 10. Rollout 1: deploy the Graph batch route (host `i-0cc925c3dd9c56185`, `/opt/bskg`)
  - [x] 10.1 Build and restart Graph
    - Update the checkout in `/opt/bskg` to the commit of task 1, then run `cd /opt/bskg/deploy && docker compose up -d --build bskg-api bskg-worker`
    - Verify: `curl -s -o /dev/null -w '%{http_code}\n' https://graph.belluai.com/healthz` prints `200`
    - _Requirements: 8.4_
  - [ ] 10.2 Verify the batch route with the server key
    - With the key in `/home/ubuntu/bskg-api-key.txt` as `$KEY`: `curl -s -X POST -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' -d '{"queries":[{"purl":"pkg:npm/lodash@4.17.15"}]}' https://graph.belluai.com/v1/advisories/batch | jq '.schema, .results[0].status, (.results[0].advisories|length)'` prints `1`, `"ok"` and a number above 0; the same call to `/advisories/batch` prints the same; a call without the key prints 401 (`-w '%{http_code}'`)
    - Verify: `.results[0].advisories[0]` has `id`, `aliases` and `affected[0].ranges[0].events`
    - _Requirements: 8.4, 9.1, 9.2_

- [ ] 11. Rollout 2: deploy Intel (`/home/ubuntu/bellu-intel/deploy/terraform`)
  - [ ] 11.1 Upload and redeploy Intel
    - `terraform apply`, then run the `redeploy_command` output (`aws ssm send-command … /usr/local/bin/bellu-redeploy`)
    - Verify: `curl -s -o /dev/null -w '%{http_code}\n' -H 'Authorization: Bearer bat_invalid' https://intel.belluai.com/graph/v1/sources` prints `401`, and `curl -s -o /dev/null -w '%{http_code}\n' https://intel.belluai.com/healthz` prints `200`
    - _Requirements: 8.1, 1.2_
  - [ ] 11.2 Verify the gateway with a real token
    - Sign in once with the device flow (`POST https://intel.belluai.com/oauth/device_authorization`, approve in the browser, poll `/oauth/token`), keep `access_token` in `$TOKEN`
    - Verify: `curl -s -H "Authorization: Bearer $TOKEN" https://intel.belluai.com/graph/v1/sources | head -c 200` returns JSON; `curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $TOKEN" https://intel.belluai.com/graph/v1/status` prints `404`; on the host, `docker compose logs api-server --no-color | grep -c -F "$(cat /opt/bellu-intel/secrets/BSKG_API_KEY)"` prints `0`
    - _Requirements: 1.1, 2.2, 4.4_
  - [ ] 11.3 Verify the batch endpoint with a real token
    - Verify: `curl -s -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{"queries":[{"purl":"pkg:npm/lodash@4.17.15"}]}' https://intel.belluai.com/graph/advisories/batch | jq '.schema, .results[0].status, (.results[0].advisories|length)'` prints `1`, `"ok"` and a number above 0, the same body to `/graph/v1/advisories/batch` gives the same result, and on the Intel host `docker compose exec postgres psql -U bellu -d bellu -c "select route, requests, queries from graph_usage where route = 'advisories_batch'"` shows the batch calls with `queries` equal to 1 per call
    - _Requirements: 10.1, 10.4_

- [ ] 12. Rollout 3: release and verify Bellu Code
  - [ ] 12.1 Build and verify against production
    - Verify: `go build ./... && go test ./... && go run ./tools/namecheck` exits 0; start the new `bellu serve`, sign in, then `curl -s http://127.0.0.1:<port>/api/intel/status` shows `"state":"connected"`; run one scan with the hosted source, then on the Intel host `docker compose exec postgres psql -U bellu -d bellu -c "select route, sum(requests), sum(queries) from graph_usage group by route"` lists `advisories_batch` or `vuln_get` with a count above 0
    - Verify the migration: start the new build on a profile signed in with the old build and confirm `/api/intel/status` shows `"state":"revoked"`
    - _Requirements: 6.1, 6.2, 6.4, 7.1_

- [ ] 13. Rollout 4: close public registration on Graph (host `i-0cc925c3dd9c56185`)
  - [ ] 13.1 Turn off key registration
    - Set `BSKG_ALLOW_KEY_REGISTRATION=false` (or remove the line) in `/opt/bskg/deploy/.env`, restart the API container with `docker compose up -d` in `/opt/bskg/deploy`
    - Verify: `curl -s -o /dev/null -w '%{http_code}\n' -X POST https://graph.belluai.com/v1/keys/register` prints `404`, and `curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $INTEL_SERVER_KEY" https://graph.belluai.com/v1/sources` prints `200`
    - _Requirements: 8.2_
  - [ ] 13.2 Revoke the test key
    - On the host run `bskg apikey revoke install-8d98db284246c82e` (same container image as the API)
    - Verify: `curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $TEST_KEY" https://graph.belluai.com/v1/sources` prints `401`
    - _Requirements: 8.3_

## Notes

- Tasks marked `*` (1.8, 5.6, 5.10, 8.4) are optional and can be skipped; every other property and unit test task is required before task 10.
- Tasks 10 to 13 change production and must run in order: Graph, then Intel, then Bellu Code, then close registration.
- Per-install keys already given to older Bellu Code builds stay valid at Graph after task 13; Graph has no bulk revoke.
- A self-hosted graph needs a build with task 1 for the Engine's batch call to work; older builds answer 404 for it.

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "tasks": ["1.1", "3.1", "4.1", "7.1"] },
    { "id": 1, "tasks": ["1.2", "3.2", "4.3", "7.3"] },
    { "id": 2, "tasks": ["1.3", "1.4", "1.5", "3.3", "4.2", "7.2", "8.1"] },
    { "id": 3, "tasks": ["1.6", "1.7", "4.4", "5.1", "5.3", "5.5", "5.7", "8.2"] },
    { "id": 4, "tasks": ["1.8", "5.2", "5.4", "5.6", "5.8", "5.9", "8.3"] },
    { "id": 5, "tasks": ["5.10", "8.4"] },
    { "id": 6, "tasks": ["10.1"] },
    { "id": 7, "tasks": ["10.2"] },
    { "id": 8, "tasks": ["11.1"] },
    { "id": 9, "tasks": ["11.2"] },
    { "id": 10, "tasks": ["11.3"] },
    { "id": 11, "tasks": ["12.1"] },
    { "id": 12, "tasks": ["13.1"] },
    { "id": 13, "tasks": ["13.2"] }
  ]
}
```
