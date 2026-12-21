# Implementation Plan: Bellu Intel Login

## Overview

Order: bellu-intel server side (`/home/ubuntu/bellu-intel`), then the bellu-code-next server (`/home/ubuntu/bellu-code-next`), then the generated client, the web UI and the CLI. Go property tests use `pgregory.net/rapid`; web property tests use `fast-check`. Every property test runs at least 100 iterations and carries the comment `Feature: bellu-intel-login, Property N: <title>`. Tasks marked `*` are optional. Paths in tasks 1 to 6 are relative to bellu-intel; paths in tasks 7 to 14 are relative to bellu-code-next.

## Tasks

- [x] 1. bellu-intel: schema and pure logic
  - [x] 1.1 Add migration `migrations/0003_oauth_server.up.sql` and `.down.sql`
    - Create `oauth_clients` (seed `bellu-code`), `oauth_codes`, `oauth_device_codes`, `oauth_grants`, `oauth_tokens` as in the design
    - Check that `migrations/embed.go` picks the files up
    - _Requirements: 8.3, 8.1_
  - [x] 1.2 Create `internal/oauth/{pkce,redirect,usercode,limits}.go`
    - `VerifyS256`, `MatchRedirect` (exact or loopback, any port, fixed path), `NewUserCode`, `FormatUserCode`, `NormalizeUserCode`, fixed-window limiter with injectable clock
    - _Requirements: 1.2, 1.3, 3.1, 5.7, 5.6, 8.4_
  - [x] 1.3 Write property test for redirect matching
    - **Property 1: Redirect URI matching**
    - **Validates: Requirements 1.2, 1.3**
  - [x] 1.4 Write property test for PKCE
    - **Property 2: PKCE round trip**
    - **Validates: Requirements 3.1, 10.1**
  - [x] 1.5 Write property test for user codes
    - **Property 5: User code format round trip**
    - **Validates: Requirements 5.7**
  - [x] 1.6 Write property test for rate limit windows
    - **Property 7: Rate limit windows**
    - **Validates: Requirements 5.6, 8.4**

- [x] 2. bellu-intel: store, key issuer and server skeleton
  - [x] 2.1 Create `internal/oauth/store.go` and `memstore.go`
    - `Store` interface: codes (create, consume once), device codes (create, lookup by user code, decide, poll with interval update, redeem), grants (create with key reference, revoke, mark key revoked, list pending), tokens (issue, rotate with reuse detection, revoke by grant), sweep
    - `MemStore` implements it for development and tests; all lookups by SHA-256
    - _Requirements: 3.2, 3.4, 4.1, 4.2, 8.1, 8.6, 8.8_
  - [x] 2.2 Create `internal/oauth/pgstore.go`
    - Implement `Store` on the 0003 tables; consume code and create grant in one transaction; `FOR UPDATE` on refresh rotation
    - _Requirements: 3.2, 4.2, 8.1, 8.6_
  - [x] 2.3 Create `internal/oauth/issuer.go`
    - `KeyIssuer` interface, a BSKG register-based implementation (`Revoke` returns `ErrRevokeUnsupported`), and an in-memory fake for tests
    - _Requirements: 6.1, 6.3, 6.4, 6.5_
  - [x] 2.4 Export `auth.Service.CurrentUser` and `auth.SameOrigin`; raise the `safeNext` limit to 1024 for `/oauth/authorize`; create `internal/oauth/server.go`
    - `Server`, `Config`, `New`, `Register`, JSON and error helpers, token and code generators with at least 128 bits
    - _Requirements: 1.5, 2.5, 8.2_

- [x] 3. bellu-intel: endpoints and wiring
  - [x] 3.1 Create `internal/oauth/authorize.go`
    - `GET /oauth/authorize` with the error rules of Requirement 1, redirect to `/login?next=` without a session, redirect to `/consent` with a session
    - `GET` and `POST /api/oauth/consent`: describe the request, approve or deny, create the code, return `redirectUrl`
    - _Requirements: 1.1, 1.2, 1.3, 1.4, 1.5, 1.6, 2.1, 2.2, 2.3, 2.5_
  - [x] 3.2 Create `internal/oauth/token.go`
    - `POST /oauth/token` for `authorization_code`, `refresh_token` and `device_code`; issue the Install_Key and create the Grant on first issue; fixed `invalid_grant` body; `POST /oauth/revoke`
    - _Requirements: 3.1, 3.2, 3.3, 3.4, 3.5, 3.6, 4.1, 4.2, 4.3, 4.4, 6.1, 6.2, 6.3, 6.4, 7.1, 7.2_
  - [x] 3.3 Create `internal/oauth/device.go`
    - `POST /oauth/device`, `POST /api/oauth/device/lookup` and `/decision`, poll spacing and `slow_down`, per-IP and per-session limits, poll short circuit
    - _Requirements: 5.1, 5.3, 5.4, 5.5, 5.6, 5.7, 8.4, 8.5_
  - [x] 3.4 Wire the server in `cmd/api-server/main.go`
    - Register routes, build the issuer from `BSKG_BASE_URL`, start the sweep and pending-revocation retry, log grant events without secrets; add `handle /oauth/*` to `deploy/Caddyfile`; document variables in `.env.example`
    - _Requirements: 6.5, 8.6, 8.7_

- [x] 4. bellu-intel: property and flow tests
  - [x] 4.1 Write property test for single-use codes
    - **Property 3: Authorization code is single use**
    - **Validates: Requirements 3.2, 3.4**
  - [x] 4.2 Write property test for refresh rotation
    - **Property 4: Refresh rotation**
    - **Validates: Requirements 4.1, 4.2, 4.3**
  - [x] 4.3 Write property test for the device polling state machine
    - **Property 6: Device code polling state machine**
    - **Validates: Requirements 5.3, 5.4, 5.5**
  - [x] 4.4 Write property test for hash-only storage and log hygiene
    - **Property 8: Only hashes at rest, no secrets in logs**
    - **Validates: Requirements 6.2, 8.1, 8.7**
  - [x] 4.5 Write property test for uniform failures on the Intel_Server
    - **Property 9: Failures do not leak detail**
    - **Validates: Requirements 3.5**
  - [x] 4.6 Write `httptest` flow tests for the Intel_Server
    - Popup flow and device flow end to end with a fake issuer; issuer failure creates no Grant; revoke is idempotent; TTL constants
    - _Requirements: 1.4, 1.5, 1.6, 2.2, 2.3, 3.3, 3.6, 5.1, 6.3, 7.1, 7.2_
  - [x]* 4.7 Write Postgres integration test
    - Apply 0003 up and down; repeat the single-use and rotation checks on `PgStore`
    - _Requirements: 8.3, 8.8_

- [x] 5. bellu-intel: console pages
  - [x] 5.1 Create `console/src/pages/Consent.tsx` and `Device.tsx`, add the `/consent` and `/device` routes inside `RequireAuth`, and add API calls
    - Consent shows Client, unverified Device_Name and email; Device takes a code, shows the same details, then Approve or Deny
    - _Requirements: 2.1, 2.2, 2.3, 5.2_
  - [x] 5.2 Make `Login.tsx` leave the SPA for a `next` that starts with `/oauth/`; add frame headers for `/consent` and `/device` in `deploy/console.Caddyfile`
    - _Requirements: 1.5, 2.4_
  - [x]* 5.3 Write console tests for the Consent and Device pages
    - Render, approve, deny, wrong code message
    - _Requirements: 2.1, 5.2, 5.6_

- [x] 6. Checkpoint - bellu-intel complete
  - Ensure all tests pass, ask the user if questions arise.

- [x] 7. bellu-code-next: configuration and key manager
  - [x] 7.1 Add the `Intel` section to `internal/core/config` (`URL`, `DefaultIntelURL`, schema default) and the `BELLU_INTEL_URL` override
    - Reuse the https-or-loopback rule; error names `intel.url`; keep `schema_test.go` green
    - _Requirements: 9.1, 9.2, 9.3_
  - [x] 7.2 Add `Manager.Set(ctx, key)` to `internal/bskgkey` and test it
    - Same vault and precedence rules as `Register`; applies the key to the client
    - _Requirements: 10.8, 12.3, 13.3_
  - [x] 7.3 Write property test for Intel URL validation
    - **Property 10: Intel URL validation**
    - **Validates: Requirements 9.3**

- [x] 8. bellu-code-next: `internal/intellogin`
  - [x] 8.1 Create `client.go`
    - `AuthorizeURL` (S256, state, Device_Name), `ExchangeCode`, `DeviceStart`, `DeviceToken`, `Refresh`, `Revoke`; no redirects, timeout and body cap, cause labels only
    - _Requirements: 10.1, 10.2, 11.1, 12.5_
  - [x] 8.2 Create `flows.go` and `store.go`
    - State map with 10 minute TTL, cap of 8, single-use `Take`; one pending device flow; Vault entries `intel/refresh_token` and `intel/account`
    - _Requirements: 10.1, 11.5, 12.3_
  - [x] 8.3 Create `service.go`
    - `Start`, `Callback`, `DeviceStart`, `DevicePoll`, `Status`, `Disconnect`; loopback check; poll spacing; hourly verify and `revoked`; apply key, refresh the cache collector and switch mode to `both` through an injected hook
    - _Requirements: 10.1, 10.2, 10.3, 10.4, 10.6, 10.8, 11.1, 11.2, 11.3, 11.4, 11.5, 12.1, 12.3, 12.4, 12.5, 12.6, 13.1, 13.2, 13.3_
  - [x] 8.4 Create the fake Intel server `internal/intellogin/intellogintest`
    - `httptest` server for authorize redirect, token (all grants, `slow_down`, `invalid_grant`), device and revoke, with switches for errors and delay
    - _Requirements: 10.4, 11.2, 13.2_
  - [x] 8.5 Write property test for connect state handling
    - **Property 11: Connect state is single use and expires**
    - **Validates: Requirements 10.1, 10.6**
  - [x] 8.6 Write property test for client poll spacing
    - **Property 12: Client poll spacing**
    - **Validates: Requirements 11.2, 11.3**
  - [x] 8.7 Write property test for Disconnect
    - **Property 14: Disconnect always clears**
    - **Validates: Requirements 13.1, 13.2**

- [x] 9. bellu-code-next: contract operations and wiring
  - [x] 9.1 Create `internal/core/httpapi/intel.go`
    - Declare `intel.connect.start`, `intel.callback` (public), `intel.device.start`, `intel.device.poll`, `intel.status`, `intel.disconnect`; add `IntelLogin` to `Deps`; callback HTML page with nonce and CSP, plus fixed failure page
    - _Requirements: 10.1, 10.3, 10.4, 10.5, 10.6, 10.7, 11.1, 11.2, 12.1, 13.1, 16.1_
  - [x] 9.2 Wire the service in `cmd/bellu/serve.go`
    - Credential-store vault adapter, `bskgKeys.Set` and refresh callback, redirect base from the bound listener (loopback IP literal), audited mode change with actor `intel-login`, startup apply without network
    - _Requirements: 10.2, 10.8, 12.4, 12.6_
  - [x] 9.3 Regenerate the route table
    - Update `internal/server/routes/testdata/operations.json` and `routes.yaml`; only `GET /api/intel/callback` is public
    - _Requirements: 10.7, 16.2_
  - [x] 9.4 Write handler tests against the fake Intel server
    - Popup connect, device connect, `callback_unreachable`, status shape, vault entries, hourly verify to `revoked`, disconnect with the env key set
    - _Requirements: 10.2, 10.3, 10.4, 10.5, 11.1, 11.4, 11.5, 12.1, 12.3, 12.5, 13.3_
  - [x] 9.5 Write property test for secret hygiene
    - **Property 13: Secrets never leave the server**
    - **Validates: Requirements 11.1, 12.2**
  - [x] 9.6 Write property test for callback failure pages
    - **Property 9: Failures do not leak detail**
    - **Validates: Requirements 10.6**

- [x] 10. Checkpoint - bellu-code-next server complete
  - Ensure all tests pass, ask the user if questions arise.

- [x] 11. Generated client
  - [x] 11.1 Run `go run ./tools/openapigen` and `go run ./tools/clientgen`
    - Commit `api/openapi.json` and the regenerated `web/packages/client/src/gen`; do not edit `gen` by hand; verify with `-check`
    - _Requirements: 16.1, 16.5_
  - [x] 11.2 Add the optional `intel` member to the scans API in `web/packages/client/src/scans.ts` and export its types from `index.ts`
    - Wrap `intel.status`, `connect.start`, `device.start`, `device.poll`, `disconnect`
    - _Requirements: 14.8_

- [x] 12. Web: Scanners banner
  - [x] 12.1 Create `web/packages/app/src/scanners/intel.ts`
    - `createIntelState(api)` with the states of the design, injected timers, 2 second status polling, popup helper and `postMessage` listener that checks origin
    - _Requirements: 14.1, 14.2, 14.3, 14.4, 14.6_
  - [x] 12.2 Create `web/packages/app/src/scanners/intel-banner.tsx`
    - Sign-in button, **Use a code instead**, code view with Cancel, connected view with email and **Disconnect**, error view; theme tokens only
    - _Requirements: 14.1, 14.4, 14.5, 14.6, 14.7_
  - [x] 12.3 Replace the `!dbInstalled` Alert in `web/packages/app/src/scanners/page.tsx` with the banner
    - Hide the "No CVE database installed" warning while connected; keep the CVE status line
    - _Requirements: 14.1, 14.5_
  - [x] 12.4 Write property test for the banner state machine
    - **Property 15: Banner state machine**
    - **Validates: Requirements 14.1, 14.2, 14.4, 14.5, 14.6**
  - [x] 12.5 Write banner tests in `web/packages/app/test/intel-banner.test.tsx`
    - Disconnected, popup pending, popup blocked falls back to code, device pending, connected with email, Disconnect, denied, expired, revoked
    - _Requirements: 14.1, 14.2, 14.3, 14.4, 14.5, 14.6_

- [x] 13. CLI
  - [x] 13.1 Create `cmd/bellu/intel.go` with `login`, `status`, `logout`
    - Register in `commands` and `helpLines`; resolve the server like `bellu open`; device flow printing code and URL; exit codes per Requirement 15
    - _Requirements: 15.1, 15.2, 15.3, 15.4, 15.5, 15.6_
  - [x] 13.2 Write CLI tests with `runCLI` and a fake server
    - Login connected, denied, expired; status output; logout with and without upstream revoke; no server running
    - _Requirements: 15.1, 15.2, 15.3, 15.4, 15.5, 15.6_

- [x] 14. Final checkpoint - repository checks
  - Run `go vet ./...`, `go test ./...`, `go run ./tools/openapigen -check`, `go run ./tools/clientgen -check`, `go run ./tools/namecheck` and the web tests in bellu-code-next; run `go test ./...` and `npm test` in bellu-intel. Ensure all tests pass, ask the user if questions arise.
  - _Requirements: 16.1, 16.3, 16.4, 16.5_

## Notes

- Tasks marked `*` are optional and can be skipped for a faster first version.
- Open questions in the design (BSKG revoke, mode switch, desktop popup) should be settled before tasks 3.2, 8.3 and 12.1.
- Property tests validate universal properties; example tests cover specific flows and edge cases.

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "tasks": ["1.1", "1.2"] },
    { "id": 1, "tasks": ["1.3", "1.4", "1.5", "1.6", "2.1", "2.3"] },
    { "id": 2, "tasks": ["2.2", "2.4"] },
    { "id": 3, "tasks": ["3.1", "3.2", "3.3"] },
    { "id": 4, "tasks": ["3.4", "5.1", "5.2"] },
    { "id": 5, "tasks": ["4.1", "4.2", "4.3", "4.4", "4.5", "4.6", "4.7", "5.3"] },
    { "id": 6, "tasks": ["7.1", "7.2"] },
    { "id": 7, "tasks": ["7.3", "8.1", "8.2", "8.4"] },
    { "id": 8, "tasks": ["8.3"] },
    { "id": 9, "tasks": ["8.5", "8.6", "8.7", "9.1"] },
    { "id": 10, "tasks": ["9.2", "9.3"] },
    { "id": 11, "tasks": ["9.4", "9.5", "9.6"] },
    { "id": 12, "tasks": ["11.1"] },
    { "id": 13, "tasks": ["11.2", "13.1"] },
    { "id": 14, "tasks": ["12.1", "13.2"] },
    { "id": 15, "tasks": ["12.2"] },
    { "id": 16, "tasks": ["12.3"] },
    { "id": 17, "tasks": ["12.4", "12.5"] }
  ]
}
```
