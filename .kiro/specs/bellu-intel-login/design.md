# Design Document: Bellu Intel Login

## Overview

A user clicks **Sign in to Bellu Intel**, approves in a browser against their Bellu account, and the Bellu_Server receives a per-install BSKG key. Two repositories change:

- **bellu-intel** gains an OAuth 2.1 authorization server for first-party clients: `GET /oauth/authorize`, `POST /oauth/token`, `POST /oauth/device`, `POST /oauth/revoke`, plus console pages `/consent` and `/device`. It builds on `internal/auth` (sessions, `Store`/`MemStore`/`PgStore` split) and `migrations/`.
- **bellu-code-next** gains `internal/intellogin` (OAuth client and flow state), contract operations under `/api/intel/*`, a Scanners banner, and `bellu intel login|status|logout`.

The Install_Key goes through the existing `bskgkey.Manager` into the Vault entry `cve/bskg_api_key`, so `bskgcache`, `internal/seek/bskg` and the bellu-scan child pick it up unchanged.

### Design decisions

| Decision | Reason |
|---|---|
| Authorization code + PKCE S256 for popup, RFC 8628 device grant for remote and CLI | Both are standard; no secret is embedded in the binary (public client). |
| The Bellu_Server runs the OAuth client, not the browser | One Connection per server, shared by web, desktop and CLI. The PKCE verifier never reaches a browser. |
| Loopback redirect only (`http://127.0.0.1:<port>/api/intel/callback`) | RFC 8252 any-port rule. A remote server cannot register its own host, so it uses the device flow. |
| Connection status is polled; `postMessage` is only a hint | The desktop app opens the system browser, so there is no opener to message. Polling works everywhere. |
| Intel issues the Install_Key at token time, not at approval time | Intel never stores plaintext. The key is returned once in the token response, in the same transaction that consumes the code. |
| Refresh token is kept for liveness and revocation checks | The Install_Key is the working credential. The refresh grant tells the Bellu_Server when the user revoked the install. |

### Rejected alternatives

- **Key in a config file** (`bskg.api_key` in the JSON config, or `BELLU_CVE_BSKG_API_KEY` in a dotfile). Rejected: it is plaintext on disk, ends up in backups and git, is edited by several clients, is not tied to an account and cannot be revoked per install. The env var stays as an operator override only.
- **Browser-held token** (localStorage or cookie per client). Rejected: every client would sign in separately, the CLI has no browser storage, scanners and the cache collector run on the server and need the key there, and a token in page storage is exposed to XSS.
- **Popup only**. Rejected: it cannot work when the browser is not on the server's loopback (EC2, containers).
- **Anonymous `POST /v1/keys/register` as the only path**. Kept as the existing fallback, but it ties no key to an account and cannot be revoked by the user.

## Architecture

```mermaid
sequenceDiagram
    participant UI as Bellu_App popup
    participant BS as Bellu_Server
    participant B as Browser (popup)
    participant IS as Intel_Server
    UI->>BS: POST /api/intel/connect/start
    BS-->>UI: authorize URL (state, S256 challenge)
    UI->>B: open popup
    B->>IS: GET /oauth/authorize
    IS-->>B: login if needed, then /consent
    B->>IS: Approve
    IS-->>B: 302 http://127.0.0.1:PORT/api/intel/callback?code&state
    B->>BS: GET /api/intel/callback
    BS->>IS: POST /oauth/token (code, verifier)
    IS-->>BS: tokens, bskg_api_key, account
    BS-->>B: "Connected" page (postMessage, close)
    UI->>BS: GET /api/intel/status (poll)
    BS-->>UI: connected, email
```

```mermaid
sequenceDiagram
    participant C as Bellu_App or Bellu_CLI
    participant BS as Bellu_Server
    participant IS as Intel_Server
    participant U as User on any device
    C->>BS: POST /api/intel/device/start
    BS->>IS: POST /oauth/device
    IS-->>BS: device_code, user_code, uri
    BS-->>C: user_code, uri (device_code stays on server)
    U->>IS: /device, enter code, Approve
    loop every interval
        C->>BS: POST /api/intel/device/poll
        BS->>IS: POST /oauth/token (device_code)
        IS-->>BS: authorization_pending, slow_down, or tokens
    end
    BS-->>C: connected
```

## Components and Interfaces

### bellu-intel

**`internal/oauth`** (new, mirrors the layout of `internal/auth`):

| File | Purpose |
|---|---|
| `server.go` | `Server`, `Config{PublicURL, Clients, Issuer}`, `Register(mux)`. Uses `auth.Service.CurrentUser(r)` (new exported wrapper of `current`) and `auth.SameOrigin`. |
| `authorize.go` | `GET /oauth/authorize`, JSON helpers `GET/POST /api/oauth/consent`. |
| `token.go` | `POST /oauth/token` for the three grants, `POST /oauth/revoke`. |
| `device.go` | `POST /oauth/device`, `POST /api/oauth/device/lookup`, `POST /api/oauth/device/decision`. |
| `pkce.go`, `redirect.go`, `usercode.go` | Pure functions: `VerifyS256`, `MatchRedirect`, `NewUserCode`, `FormatUserCode`, `NormalizeUserCode`. |
| `limits.go` | Fixed-window limiters (device creation per IP, user-code lookups per session, poll spacing per device code). |
| `store.go`, `memstore.go`, `pgstore.go` | `Store` interface and its two implementations, same pattern as `auth`. |
| `issuer.go` | `KeyIssuer` interface: `Issue(ctx, label) (key, name string, err error)` and `Revoke(ctx, name) error`. |

**Wiring** (`cmd/api-server/main.go`): `oauth.New(cfg, store, issuer, sessions, logger).Register(mux)`. The store is the same `auth.Store` backend choice (Postgres, or memory without `DB_HOST`). A background sweep deletes rows expired for more than 24 hours and retries pending key revocations.

**Edge**: `deploy/Caddyfile` adds `handle /oauth/*` to `api-server:8080`. `deploy/console.Caddyfile` adds `X-Frame-Options: DENY` and `frame-ancestors 'none'` for `/consent` and `/device`.

**Console** (`console/src`): pages `Consent.tsx` and `Device.tsx` inside `RequireAuth`, calling the `/api/oauth/*` JSON routes. `Login.tsx` must leave the SPA for a `next` that starts with `/oauth/` (`window.location.assign`), because React Router would otherwise rewrite it to `/`. `auth.safeNext` and `safeNext` in `auth.go` accept `/oauth/authorize` with up to 1024 characters.

**Endpoints**

| Route | Auth | Notes |
|---|---|---|
| `GET /oauth/authorize` | session (else redirect to `/login`) | Validates, then redirects to `/consent?…`. |
| `GET /api/oauth/consent` | session | Returns Client name, Device_Name, Account email for the request in the query. |
| `POST /api/oauth/consent` | session, same origin, JSON | `{params, decision}` returns `{redirectUrl}`. |
| `POST /oauth/device` | none, rate limited | Form body `client_id`, `device_name`. |
| `POST /api/oauth/device/lookup`, `/decision` | session, same origin, JSON | User_Code in, Client and Device_Name out; then approve or deny. |
| `POST /oauth/token` | none (public client) | Form body per RFC 6749 and RFC 8628. |
| `POST /oauth/revoke` | none, token is the credential | RFC 7009. |

**Token response** (extends RFC 6749 with two fields on first issue):

```json
{"access_token":"…","refresh_token":"…","token_type":"Bearer","expires_in":900,
 "bskg_api_key":"bskg_…","bskg_base_url":"https://graph.belluai.com",
 "account":{"email":"a@b.c","name":"A"}}
```

**Key issuance dependency.** BSKG today exposes only the anonymous `POST /v1/keys/register` (one key per call, rate limited per TCP peer, so all Intel calls share one budget) and has no HTTP revoke; `apikey.Store.Revoke(name)` is internal to BSKG. `KeyIssuer` hides this. The first implementation uses the public register route and returns `ErrRevokeUnsupported` from `Revoke`, which leaves revocations in the pending state of Requirement 6.5. Real revocation needs a small BSKG change (admin create and revoke routes authorised by Intel's service key). That change is outside the two repositories and is listed under Open Questions.

### bellu-code-next

**`internal/core/config`**: new section `Intel{URL}` with `DefaultIntelURL = "https://intel.belluai.com"` and schema tag `default=…`, as for `BSKG`. `BELLU_INTEL_URL` overrides the file. Validation reuses the https-or-loopback rule of `config.ValidateBSKGURL`.

**`internal/intellogin`** (new):

| Type | Responsibility |
|---|---|
| `Client` | HTTP calls to Intel: `AuthorizeURL`, `ExchangeCode`, `DeviceStart`, `DeviceToken`, `Refresh`, `Revoke`. No redirects, 10 s timeout, 1 MiB body cap, errors carry a cause label only. |
| `Flows` | In-memory `state → {verifier, redirectURI, expires}` (10 min, at most 8) and one pending device flow. Single-use `Take(state)`. |
| `Service` | `Start`, `Callback`, `DeviceStart`, `DevicePoll`, `Status`, `Disconnect`. Holds a mutex; one Connection. |
| `Store` | Vault access for `intel/refresh_token` and `intel/account` (JSON: email, name, Intel URL, verified-at). The Install_Key is written through `bskgkey.Manager` to `cve/bskg_api_key`. |

`bskgkey.Manager` gains `Set(ctx, key)`, which stores in the Vault, replaces the in-memory key and calls `apply`, with the same precedence rules as `Register`. `Remove` is reused by Disconnect.

**HTTP** (`internal/core/httpapi/intel.go`, same pattern as `mcp_auth.go`): handlers call an `IntelLogin` interface in `Deps`, and are declared with `declare(contract.Op{…})`.

| Operation id | Route | Public |
|---|---|---|
| `intel.connect.start` | `POST /api/intel/connect/start` | no |
| `intel.callback` | `GET /api/intel/callback` | yes (state is the credential) |
| `intel.device.start` | `POST /api/intel/device/start` | no |
| `intel.device.poll` | `POST /api/intel/device/poll` | no |
| `intel.status` | `GET /api/intel/status` | no |
| `intel.disconnect` | `DELETE /api/intel/connection` | no |

The callback answers an HTML page with a per-request nonce and `Content-Security-Policy: default-src 'none'; script-src 'nonce-…'`. The page contains fixed text and a script that calls `window.opener.postMessage({type:"bellu-intel-connected"}, location.origin)` and `window.close()`.

**Wiring** (`cmd/bellu/serve.go`): after the listener is bound, the redirect base is set as for `mcpOAuth.Redirect`, using `dialHost`. `BELLU_PUBLIC_URL` is ignored for the Intel redirect, because Intel accepts loopback only. If the listener host is not loopback, `Start` answers 409 `callback_unreachable`. After a Connection is stored, the Service calls `bskgKeys.Set`, the `onChange` refresh used by `bskgKeyAPI`, and the audited `SetModeAudited("both", "intel-login")` when the mode is `db` and Graph_Mode is on.

**CLI** (`cmd/bellu/intel.go`): `intel login|status|logout` registered in `commands` and `helpLines`. It is an HTTP client of the running Bellu_Server, resolving host, port and password the same way `bellu open` does, and calls the same `/api/intel/*` routes. It never touches the Vault directly, so the running server's in-memory key stays correct.

**Web**:

- `web/packages/client/src/gen` is regenerated and gains `intel.*` operations. `web/packages/client/src/scans.ts` (hand-written) adds an optional `intel` member to the scans API that wraps them, next to `cveStatus`.
- `web/packages/app/src/scanners/intel.ts`: state machine `createIntelState(api)` in the style of `cve.ts`, with states `loading`, `disconnected`, `popup`, `device{userCode,uri,expiresAt}`, `connected{email}`, `failed{reason}`, `unsupported`. Polling intervals are injected for tests.
- `web/packages/app/src/scanners/intel-banner.tsx`: renders the banner. `page.tsx` replaces the `!dbInstalled` Alert with it. Only theme tokens and existing `ui` components are used.

## Data Models

### bellu-intel migration `0003_oauth_server`

```sql
CREATE TABLE oauth_clients (
  client_id     TEXT PRIMARY KEY,
  name          TEXT NOT NULL,
  redirect_uris TEXT[] NOT NULL DEFAULT '{}',   -- exact matches
  allow_loopback BOOLEAN NOT NULL DEFAULT false, -- RFC 8252, fixed path
  loopback_path TEXT,
  grant_types   TEXT[] NOT NULL
);
INSERT INTO oauth_clients VALUES ('bellu-code','Bellu Code','{}',true,'/api/intel/callback',
  '{authorization_code,refresh_token,urn:ietf:params:oauth:grant-type:device_code}');

CREATE TABLE oauth_codes (
  code_hash BYTEA PRIMARY KEY, client_id TEXT NOT NULL REFERENCES oauth_clients,
  user_id UUID NOT NULL REFERENCES users ON DELETE CASCADE,
  redirect_uri TEXT NOT NULL, code_challenge TEXT NOT NULL,
  device_name TEXT NOT NULL, expires_at TIMESTAMPTZ NOT NULL, used_at TIMESTAMPTZ,
  grant_id UUID                                   -- set on use, for replay revocation
);

CREATE TABLE oauth_device_codes (
  device_code_hash BYTEA PRIMARY KEY, user_code_hash BYTEA NOT NULL UNIQUE,
  client_id TEXT NOT NULL REFERENCES oauth_clients, device_name TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending','approved','denied','redeemed')),
  user_id UUID REFERENCES users ON DELETE CASCADE,
  interval_s INT NOT NULL DEFAULT 5, last_poll_at TIMESTAMPTZ,
  expires_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE oauth_grants (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users ON DELETE CASCADE,
  client_id TEXT NOT NULL REFERENCES oauth_clients, device_name TEXT NOT NULL,
  key_name TEXT NOT NULL, key_last4 TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at TIMESTAMPTZ, key_revoked_at TIMESTAMPTZ  -- NULL key_revoked_at with revoked_at set = pending
);

CREATE TABLE oauth_tokens (
  token_hash BYTEA PRIMARY KEY, grant_id UUID NOT NULL REFERENCES oauth_grants ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('access','refresh')),
  expires_at TIMESTAMPTZ NOT NULL, used_at TIMESTAMPTZ
);
CREATE INDEX ON oauth_tokens (grant_id);
```

The down migration drops the tables in reverse order. Cleanup deletes rows expired for more than 24 hours; `oauth_grants` rows are kept for audit.

### bellu-code-next

```go
type Connection struct {      // Vault entry intel/account (JSON); key and refresh token are separate entries
    Email, Name, IntelURL string
    VerifiedAt time.Time
}
type Status struct {          // wire shape of GET /api/intel/status
    State     string // "disconnected" | "connected" | "revoked"
    Connected bool
    Email, Name, IntelURL, KeyLast4 string
}
type DeviceStart struct {     // wire shape of device/start; the device code is not in it
    UserCode, VerificationURI, VerificationURIComplete string
    ExpiresIn, Interval int
}
type DevicePoll struct{ Result string } // pending | connected | denied | expired
```

## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system-essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*

### Property 1: Redirect URI matching

For any `redirect_uri` string and any registered Client, `MatchRedirect` accepts it if and only if it equals a registered URI exactly, or it has scheme `http`, host `127.0.0.1` or `[::1]`, any port from 1 to 65535, the path `/api/intel/callback`, and no userinfo, query or fragment.

**Validates: Requirements 1.2, 1.3**

### Property 2: PKCE round trip

For any code verifier of 43 to 128 unreserved characters, the challenge computed by the Bellu_Server verifies on the Intel_Server, and for any different verifier it does not.

**Validates: Requirements 3.1, 10.1**

### Property 3: Authorization code is single use

For any approved code and any sequence of exchanges, the first valid exchange creates exactly one Grant, every later exchange answers `invalid_grant`, and the Grant is revoked after the second attempt.

**Validates: Requirements 3.2, 3.4**

### Property 4: Refresh rotation

For any sequence of refresh operations on a Grant, only the most recently issued refresh token is accepted, and presenting any earlier token revokes the Grant so that no token of it is accepted afterwards.

**Validates: Requirements 4.1, 4.2, 4.3**

### Property 5: User code format round trip

For any generated User_Code, formatting then normalizing returns the original 8 characters, every character is in `BCDFGHJKLMNPQRSTVWXZ`, and any change of letter case or hyphen placement normalizes to the same value.

**Validates: Requirements 5.7**

### Property 6: Device code polling state machine

For any sequence of polls at any times and any user decision, a poll spaced at least one interval from the previous poll gets `authorization_pending` before the decision and the matching outcome after it, a poll sooner than the interval gets `slow_down` and raises the interval by 5 seconds, and credentials are returned at most once per Device_Code.

**Validates: Requirements 5.3, 5.4, 5.5**

### Property 7: Rate limit windows

For any sequence of attempts with timestamps, a limiter allows at most N attempts per window per key (5 unknown User_Codes per 15 minutes per session, 10 Device_Code creations per 10 minutes per IP) and allows again once the window has passed.

**Validates: Requirements 5.6, 8.4**

### Property 8: Only hashes at rest, no secrets in logs

For any issued code, token, User_Code or Install_Key, no field of any stored row and no captured log line contains its plaintext, and the stored Install_Key reference is limited to its name and last four characters.

**Validates: Requirements 6.2, 8.1, 8.7**

### Property 9: Failures do not leak detail

For any failed code exchange (unknown, expired, used, wrong verifier, wrong redirect) the Intel_Server response body is identical, and for any state and code strings the Bellu_Server callback failure page does not contain them.

**Validates: Requirements 3.5, 10.6**

### Property 10: Intel URL validation

For any string, `intel.url` validation accepts it if and only if it is an https URL, or an http URL whose host is a loopback address, with a host and without userinfo, query or fragment.

**Validates: Requirements 9.3**

### Property 11: Connect state is single use and expires

For any sequence of start and callback calls over time, a state is accepted at most once, is rejected 10 minutes after creation, and an unknown state is always rejected.

**Validates: Requirements 10.1, 10.6**

### Property 12: Client poll spacing

For any sequence of poll calls and Intel answers, the Bellu_Server contacts the Intel_Server no more often than once per current interval, and each `slow_down` raises the interval by exactly 5 seconds.

**Validates: Requirements 11.2, 11.3**

### Property 13: Secrets never leave the server

For any Install_Key, refresh token, Device_Code and Authorization_Code value, no response body, error message or log line of the Bellu_Server contains it.

**Validates: Requirements 11.1, 12.2**

### Property 14: Disconnect always clears

For any Connection and any upstream outcome (revoked, error, timeout), after Disconnect the Vault holds no `intel/` entry, the key entry is removed, and the status is `disconnected`.

**Validates: Requirements 13.1, 13.2**

### Property 15: Banner state machine

For any sequence of events (status loaded, start, popup closed, device started, poll result, cancel, disconnect, error), the Bellu_App banner is in exactly one of the states `disconnected`, `popup`, `device`, `connected`, `failed`, and the "No CVE database installed" warning is never shown in `connected`.

**Validates: Requirements 14.1, 14.2, 14.4, 14.5, 14.6**

## Error Handling

**Intel_Server.** Authorize errors follow RFC 6749 section 4.1.2.1: an invalid `client_id` or `redirect_uri` gets a 400 page and no redirect; other errors redirect with `error` and `state`. Token errors use RFC 6749 JSON (`invalid_request`, `invalid_grant`, `invalid_client`, `unsupported_grant_type`, `server_error`) plus the RFC 8628 codes `authorization_pending`, `slow_down`, `access_denied`, `expired_token`. Rate limits answer 429 with `Retry-After`. If key issuance fails the code is already consumed; the client must start again, and the Intel_Server logs `key_issue_failed` with the Grant-less Account id.

**Bellu_Server.** Contract errors use the standard error body: 409 `callback_unreachable`, 502 `intel_unreachable` (network or non-2xx from Intel, cause label only), 400 on the callback failure page, 503 when the Vault is locked. A failed exchange leaves any earlier Connection untouched. A Vault write failure after a successful exchange revokes the new Grant upstream on a best-effort basis and returns 500.

**Bellu_App.** `failed{reason}` shows a short message from the error code and the sign-in button. A closed popup without `connected` after 10 minutes of polling returns to `disconnected`.

## Testing Strategy

Property-based testing applies: PKCE, redirect matching, code formats, token rotation, limiters, the polling state machine, URL validation and the banner reducer are pure or in-memory logic with large input spaces. Infrastructure and rendering use example tests.

- **Libraries.** Go: `pgregory.net/rapid` (already in both `go.mod` files). Web: `fast-check` and `vitest` with `@solidjs/testing-library`, as in `web/packages/app/test`. Each property is one test, runs at least 100 iterations, and carries the comment `Feature: bellu-intel-login, Property N: <title>`.
- **bellu-intel.** Unit and property tests in `internal/oauth` run against `MemStore`. A Postgres integration test (guarded like the existing `pgstore` tests) applies `0003` up and down and repeats the single-use and rotation properties against `PgStore`. `httptest` drives the full authorize, consent, token and device flows with a fake `KeyIssuer`. Console pages get example tests with the existing vitest setup.
- **bellu-code-next.** Go tests run `intellogin` and the `/api/intel/*` handlers against an `httptest` fake Intel server that implements authorize redirects, token, device and revoke, including `slow_down`, `invalid_grant` and timeouts. A fake Vault records writes. Contract tests cover the route table and the generated operations. CLI tests run `runCLI` with a fake server and check output and exit codes.
- **Web.** Banner tests in `web/packages/app/test/intel-banner.test.tsx` mount `ScannersPage` with a fake `api.intel`, in the style of `scanners-page.test.tsx`, and cover disconnected, popup pending, device pending, connected, revoked and failed. The existing `source-rules.test.ts` guards theme tokens.
- **Repository checks.** `go run ./tools/openapigen -check`, `go run ./tools/clientgen -check`, `go run ./tools/namecheck`, `go vet ./...` and `go test ./...` in both repositories where applicable.

## Open Questions

1. **BSKG revoke.** Per-install revocation needs BSKG admin routes (create and revoke by name, authorised by Intel's service key). Until they exist, Disconnect clears the server and revokes the Grant at Intel, but the Install_Key remains valid at BSKG. Confirm whether the BSKG change is in scope.
2. **Mode switch.** Requirement 12.6 moves the CVE mode from `db` to `both` on connect, so the key is used. Confirm that this default is wanted.
3. **Desktop popup.** The design assumes the desktop shell opens `window.open` URLs in the system browser and that the loopback callback is reachable from there. Verify against `desktop/` once it lands.
