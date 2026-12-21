# Requirements Document

## Introduction

Bellu Code reaches the hosted Bellu Graph only through a gateway on Bellu Intel (`https://intel.belluai.com/graph/*`). Bellu Code authenticates with the Intel access token from the existing PKCE/device sign-in. Intel holds the only key that Bellu Graph accepts (its private `BSKG_API_KEY`). Intel no longer issues per-install graph keys. Intel keeps authentication, the per-Account rate limit, usage counting and key hiding, and forwards allow-listed requests to Graph, including the Engine's batch advisory call.

Bellu Graph (open source) gains a native batch route that serves the Engine's batch contract. Self-hosted graphs (Own_Graph) that run a Graph build with this route work with the Engine directly, with their own `bskg apikey create` key. The Rust bellu-scan engine is unchanged.

## Glossary

- **Intel**: The Bellu Intel service (`bellu-intel`, api-server).
- **Gateway**: The `/graph/*` route group of Intel that forwards allow-listed requests to Graph.
- **Graph**: The hosted Bellu Graph at `graph.belluai.com`.
- **Graph_API**: The Bellu Graph REST server (`bskg serve`, package `internal/api` of the Bellu-security-knowelege-graph repository). Hosted Graph and Own_Graph run the same code.
- **Batch_Route**: The Graph_API route `POST /v1/advisories/batch`, also served as `POST /advisories/batch`.
- **Server_Key**: Intel's private `BSKG_API_KEY`, the only credential Graph accepts after registration is turned off.
- **Access_Token**: The `bat_` bearer token issued by Intel's OAuth server. Its lifetime has no expiry; it stops working only when its Grant is revoked.
- **Grant**: One signed-in install (row of `oauth_grants`).
- **Account**: The Intel user that owns a Grant.
- **Allow_List**: The fixed set of method and path pairs the Gateway serves (see design).
- **Bellu_Code**: The `bellu-code-next` daemon (`bellu`).
- **Hosted_Source**: The vulnerability source `hosted` in Bellu_Code.
- **Engine**: The bellu-scan Rust vuln engine, which posts `{url}/advisories/batch` with `Authorization: Bearer <key>`, where `{url}` is the base URL it is given.
- **Batch_Query**: One element of the `queries` array of a batch request: a versioned package URL (`purl`) and an optional `page_token`.
- **Batch_Result**: One element of the `results` array of a batch response, in the Engine format.
- **Hosted_Plan**: The `vulnsource.Plan` and the CVE detail client that Bellu_Code builds for Hosted_Source.
- **Own_Graph**: A self-hosted graph configured with `vuln.graph_url` and a key from `bskg apikey create`.

## Requirements

### Requirement 1: Authenticated Gateway access

**User Story:** As an Intel operator, I want only signed-in Accounts to reach Graph through Intel, so that the Server_Key is never exposed and access can be revoked.

#### Acceptance Criteria

1. WHEN a request to `/graph/*` carries a valid Access_Token of an unrevoked Grant, THE Gateway SHALL forward the request to Graph with `Authorization: Bearer <Server_Key>`.
2. IF a request to `/graph/*` has no `Authorization` header, a header that is not `Bearer`, an unknown token, or the token of a revoked Grant, THEN THE Gateway SHALL answer 401 and send nothing to Graph.
3. THE Gateway SHALL omit every client-supplied `Authorization`, `Cookie`, and `X-Forwarded-*` header from the upstream request.
4. THE Gateway SHALL accept the Access_Token in the header format the Engine and the Bellu_Code client send (`Authorization: Bearer <token>`).
5. WHEN a Grant is revoked, THE Gateway SHALL answer 401 for that Grant's Access_Token on the next request.

### Requirement 2: Allow-listed forwarding

**User Story:** As an Intel operator, I want the Gateway to forward only the paths Bellu Code uses, so that the Server_Key cannot be used for anything else.

#### Acceptance Criteria

1. THE Gateway SHALL forward only requests that match the Allow_List by method and path.
2. IF a request does not match the Allow_List, THEN THE Gateway SHALL answer 404 and send nothing to Graph.
3. THE Gateway SHALL forward only the query parameters defined for the matched route and drop all others.
4. THE Gateway SHALL send every upstream request to the configured Graph host and SHALL NOT follow redirects.
5. IF a request path contains dot segments, an encoded slash outside the `{purl}` segment, or a NUL byte, THEN THE Gateway SHALL answer 400.

### Requirement 3: Throttling, usage and limits

**User Story:** As an Intel operator, I want per-Account throttling, usage counts and size limits, so that one install cannot exhaust the Server_Key's capacity.

#### Acceptance Criteria

1. WHEN an Account exceeds the configured requests per minute (default 300), THE Gateway SHALL answer 429 with a `Retry-After` header and send nothing to Graph.
2. THE Gateway SHALL count each forwarded request per Account, per day and per Allow_List route.
3. IF a request body exceeds 2 MiB, THEN THE Gateway SHALL answer 413 and send nothing to Graph.
4. IF an upstream response exceeds 32 MiB, THEN THE Gateway SHALL answer 502.
5. WHEN a request is forwarded, THE Gateway SHALL cancel the upstream call after 10 seconds, or 60 seconds for `POST /advisories/batch`.

### Requirement 4: Upstream error mapping

**User Story:** As an Intel operator, I want upstream failures mapped without leaking secrets, so that clients never see the Server_Key or Graph internals.

#### Acceptance Criteria

1. IF Graph answers 401 or 403, THEN THE Gateway SHALL answer 502 with code `graph_auth_failed`.
2. IF Graph answers 429, THEN THE Gateway SHALL answer 429 and pass `Retry-After` through.
3. IF Graph is unreachable or answers 5xx other than 504, THEN THE Gateway SHALL answer 503 with code `graph_unavailable`; IF Graph answers 504, THEN THE Gateway SHALL answer 504.
4. THE Gateway SHALL include the Server_Key in no response body, response header, error text, or log line.
5. THE Gateway SHALL log, per request, only the Grant id, Account id, route id, status and duration.

### Requirement 5: Single-token sign-in

**User Story:** As a user, I want sign-in to give me one token and no graph key, so that disconnecting cuts off hosted lookups.

#### Acceptance Criteria

1. WHEN Intel completes an authorization-code or device-code exchange, THE Intel OAuth server SHALL create the Grant without registering a Graph key and SHALL return no `bskg_api_key` and no `bskg_base_url`.
2. THE Intel OAuth server SHALL store each Access_Token with no expiry.
3. WHEN a refresh token is rotated, THE Intel OAuth server SHALL return a new Access_Token and SHALL expire the Grant's earlier Access_Tokens after 10 minutes.
4. WHEN a Grant is revoked by `/oauth/revoke` or refresh-reuse detection, THE Intel OAuth server SHALL delete the Grant's tokens.

### Requirement 6: Hosted lookups via Intel

**User Story:** As a Bellu Code user, I want hosted lookups to use my Intel sign-in, so that I have nothing else to configure.

#### Acceptance Criteria

1. WHEN sign-in completes, THE Bellu_Code SHALL store the Access_Token in the credential store entry `intel/access_token` and SHALL store no Graph key.
2. WHILE Intel state is `connected`, THE Bellu_Code Hosted_Plan SHALL use the URL `<intel.url>/graph` and the stored Access_Token as the key.
3. THE Bellu_Code Hosted_Plan SHALL NOT contain the host `graph.belluai.com`.
4. WHILE Intel state is `connected`, THE Bellu_Code CVE detail client SHALL use the same URL and key as the Hosted_Plan.
5. WHEN the user disconnects, THE Bellu_Code SHALL revoke the token at Intel, delete `intel/access_token`, `intel/refresh_token` and `intel/account`, and resolve the source without Hosted_Source.
6. WHERE Own_Graph is configured and Intel is not connected, THE Bellu_Code SHALL query Own_Graph directly with its own key, unchanged.

### Requirement 7: Legacy sign-in migration

**User Story:** As a user who signed in before this change, I want a clear prompt to sign in again, so that I am not left on a source that no longer works.

#### Acceptance Criteria

1. IF a Connection exists and no Access_Token is stored, THEN WHEN Bellu_Code reads Intel status, THE Bellu_Code SHALL clear the stored Intel entries, revoke the old refresh token at Intel on a best-effort basis, and report state `revoked`.
2. WHILE Intel state is `revoked`, THE Bellu_Code UI SHALL show "Your Bellu Intel connection was revoked. Sign in again."
3. WHEN a Hosted_Source lookup receives 401 from the Gateway, THE Bellu_Code SHALL clear the stored Intel entries and report state `revoked`.

### Requirement 8: Graph rollout order

**User Story:** As an operator of Graph, I want the batch route live before the Gateway and public key registration turned off after the switch, so that only Intel's key reaches Graph and no scan loses results.

#### Acceptance Criteria

1. THE Intel deployment SHALL place the Gateway route in `deploy/Caddyfile` as `handle /graph/*` to the api-server.
2. WHEN the Gateway and the token changes are live and Bellu_Code with the gateway source is released, THE Graph operator SHALL set `BSKG_ALLOW_KEY_REGISTRATION` off in `/opt/bskg/deploy/.env` on host `i-0cc925c3dd9c56185`.
3. WHEN registration is off, THE Graph operator SHALL revoke the test key `install-8d98db284246c82e`.
4. WHEN the Gateway is deployed, THE Graph at `graph.belluai.com` SHALL already serve the Batch_Route and answer a batch for `pkg:npm/lodash@4.17.15` with status `ok` and at least one advisory.

### Requirement 9: Graph batch route

**User Story:** As a Bellu Code user, I want Graph itself to answer the Engine's batch advisory call, so that hosted and self-hosted scans find vulnerabilities in one request without gaps.

#### Acceptance Criteria

1. WHEN a client with a valid API key posts `{"queries":[{"purl":…}]}` to the Batch_Route, THE Graph_API SHALL answer 200 with `schema` 1 and exactly one Batch_Result per Batch_Query, in query order, each carrying the query's `purl` string unchanged, a `status` of `ok`, `not_covered` or `error`, an `advisories` list and a `next_page_token`.
2. IF a request to the Batch_Route has no valid API key, THEN THE Graph_API SHALL answer 401 with the same body as every other `/v1` route.
3. WHEN a batch request is served, THE Graph_API SHALL count it as one request against the per-key rate limit.
4. IF the body is not valid JSON, has no `queries` array, or holds a Batch_Query whose `purl` is not a non-empty string, THEN THE Graph_API SHALL answer 400.
5. IF a batch holds more than 1000 Batch_Queries or the body exceeds 2 MiB, THEN THE Graph_API SHALL answer 413 and run no store query.
6. THE Graph_API SHALL look up each Batch_Query by its package URL without version, qualifiers and subpath, so that two queries that differ only in version return the same advisories.
7. WHEN the graph holds no package for a Batch_Query, THE Graph_API SHALL return status `ok` with an empty `advisories` list for that Batch_Result.
8. WHEN the purl type of a Batch_Query is not an ecosystem Graph covers, THE Graph_API SHALL return status `not_covered` with an empty `advisories` list for that Batch_Result.
9. IF the purl of a Batch_Query is malformed, or its lookup fails, or its `page_token` is invalid, THEN THE Graph_API SHALL return status `error` for that Batch_Result only and SHALL still answer 200 for the batch.
10. IF every store query of a batch fails, THEN THE Graph_API SHALL answer 504 for a timeout, 503 for an unreachable store, and 500 otherwise, using the existing error body.
11. THE Graph_API SHALL read the packages of a batch from the store in bulk, with at most one store query per 100 Batch_Queries, and SHALL NOT issue one query per Batch_Query.
12. THE Graph_API SHALL stop store queries after the batch time budget (default 15 seconds, setting `BSKG_BATCH_TIMEOUT`) and SHALL return status `error` for every Batch_Result not completed by then.
13. THE Graph_API SHALL map each advisory from the Vulnerability and its `AFFECTS_PACKAGE` relationship to the Engine format: `id`, `aliases`, `summary`, `severity`, `affected[].package.ecosystem` and `name`, `affected[].ranges[].events` with one of `introduced`, `fixed` or `last_affected` per event, and `bskg.cvss`, `bskg.kev` and `bskg.epss` only when the graph holds the value.
14. THE Graph_API SHALL leave out Vulnerabilities marked `rejected` and relationships marked `removed`.
15. THE Graph_API SHALL return at most 500 advisories per Batch_Result and at most 10 000 advisories per response, and WHEN more advisories exist, THE Graph_API SHALL return a signed `next_page_token` that continues the same Batch_Result when sent as `page_token`.
16. THE Graph_API SHALL produce a response that decodes with no unknown fields into the Engine's `BskgResponse` shape and passes the Engine's record validation (non-empty `id`, range `type` of `ECOSYSTEM`, exactly one non-empty field per event, scores within bounds).
17. WHILE the applied schema phase is below 2, THE Graph_API SHALL answer the Batch_Route with 404 like an unknown route.
18. WHERE Own_Graph runs a Graph build with the Batch_Route, THE Own_Graph SHALL serve the Engine's batch call directly with its own API key.

### Requirement 10: Batch forwarding

**User Story:** As an Intel operator, I want the Gateway to forward the Engine's batch call to Graph like any other route, so that Intel keeps authentication, throttling, usage counts and key hiding for it.

#### Acceptance Criteria

1. WHEN an authenticated request is `POST /graph/advisories/batch` or `POST /graph/v1/advisories/batch`, THE Gateway SHALL forward the request body unchanged to `POST /v1/advisories/batch` on Graph with the Server_Key.
2. WHEN Graph answers a forwarded batch with 200, 400, 404 or 413, THE Gateway SHALL return that status and body unchanged.
3. THE Gateway SHALL count a batch request as one request against the per-Account rate limit.
4. WHEN a batch request is forwarded, THE Gateway SHALL add 1 to the request count and the number of entries of the body's `queries` array to the query count of the `advisories_batch` usage row of the Account and day.
5. IF the body of a forwarded batch request has no `queries` array, THEN THE Gateway SHALL add 0 to the query count and still forward the request.
6. THE Gateway SHALL accept a batch response of up to 32 MiB, the limit of the Engine.
