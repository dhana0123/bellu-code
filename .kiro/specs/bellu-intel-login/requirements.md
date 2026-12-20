# Requirements Document

## Introduction

Today a Bellu Code user who wants CVE data must install a CVE database by hand and set up a BSKG API key (`BELLU_CVE_BSKG_API_KEY`, `cve.bskg_url`). This feature replaces that with one action: **Sign in to Bellu Intel**. The user signs in with their Bellu account, and the Bellu_Server stores a per-install BSKG key tied to that account. The connection lives on the server, so the web app, the desktop app and the CLI share it.

The work spans two repositories:

- **bellu-intel** (`/home/ubuntu/bellu-intel`): a first-party OAuth 2.1 authorization server added to the existing Go API and console. It reuses the existing Bellu account sessions (email code, Google, GitHub).
- **bellu-code-next** (`/home/ubuntu/bellu-code-next`): server routes, a Scanners banner in the web app, and `bellu intel login|status|logout`.

Requirements 1 to 8 apply to bellu-intel. Requirements 9 to 15 apply to bellu-code-next.

## Glossary

- **Intel_Server**: The bellu-intel `api-server` process and its console.
- **Intel_Console**: The React console served by bellu-intel, including the `/consent` and `/device` pages.
- **Bellu_Server**: The `bellu serve` process of bellu-code-next.
- **Bellu_App**: The SolidJS web app in `web/packages/app`, used in a browser or in the desktop app.
- **Bellu_CLI**: The `bellu intel` commands.
- **Account**: A Bellu account on the Intel_Server, identified by a verified email address.
- **Client**: The registered OAuth public client `bellu-code`. It has no secret.
- **Loopback_Redirect**: A redirect URI with scheme `http`, host `127.0.0.1` or `[::1]`, any port, and the path `/api/intel/callback`.
- **Authorization_Code**: A single-use code issued after the user approves a request.
- **Device_Code / User_Code**: The RFC 8628 pair. The Device_Code is polled by the Client. The User_Code is typed by the user, 8 characters from `BCDFGHJKLMNPQRSTVWXZ`, shown as `XXXX-XXXX`.
- **Grant**: The record of one approved install: Account, Client, device name, Install_Key reference, creation time and revocation time.
- **Install_Key**: A BSKG API key issued for one Grant and labelled with the device name.
- **Device_Name**: A label sent by the Client, 1 to 64 printable characters. It is self-reported and shown to the user as unverified.
- **Connection**: The state stored by the Bellu_Server after a successful sign-in: Install_Key, refresh token, Account email and Intel URL.
- **Vault**: The credential store of the Bellu_Server. The Install_Key stays in the existing entry `cve/bskg_api_key`.
- **Intel_URL**: The base URL of the Intel_Server. Default `https://intel.belluai.com`.

## Requirements

### Requirement 1: Authorization endpoint

**User Story:** As a Bellu Code user, I want to approve a sign-in request in my browser, so that Bellu Code can use my account without me copying keys.

#### Acceptance Criteria

1. WHEN `GET /oauth/authorize` receives `response_type=code`, THE Intel_Server SHALL accept the request only if `client_id` is a registered Client, `code_challenge_method` is `S256`, `code_challenge` is 43 characters of base64url, and `state` is 8 to 128 characters.
2. IF `redirect_uri` is not an exact match of a registered URI and not a Loopback_Redirect, THEN THE Intel_Server SHALL answer HTTP 400 and SHALL NOT redirect.
3. WHEN `redirect_uri` is a Loopback_Redirect, THE Intel_Server SHALL accept any port.
4. IF the request has a valid `redirect_uri` and any other parameter is invalid, THEN THE Intel_Server SHALL redirect to `redirect_uri` with `error` and `state`.
5. IF the request has no valid session, THEN THE Intel_Server SHALL redirect to `/login` with `next` set to the full authorize URL, and SHALL resume the request after sign-in.
6. WHEN the request is valid and a session exists, THE Intel_Server SHALL redirect to the Intel_Console `/consent` page with the validated parameters.

### Requirement 2: Consent screen

**User Story:** As an Account owner, I want to see what I am approving, so that I do not link an unknown device.

#### Acceptance Criteria

1. THE Intel_Console SHALL show on `/consent` the Client name, the Device_Name marked as unverified, the Account email and two actions, Approve and Deny.
2. WHEN the user approves, THE Intel_Server SHALL create a single-use Authorization_Code bound to the Account, Client, `redirect_uri`, `code_challenge` and Device_Name, and SHALL redirect to `redirect_uri` with `code` and `state`.
3. WHEN the user denies, THE Intel_Server SHALL redirect to `redirect_uri` with `error=access_denied` and `state`.
4. THE Intel_Server SHALL send `X-Frame-Options: DENY` and `Content-Security-Policy: frame-ancestors 'none'` on `/consent` and `/device`.
5. WHEN a consent or device decision is posted, THE Intel_Server SHALL require a valid session and a same-origin JSON request.

### Requirement 3: Token endpoint, authorization code grant

**User Story:** As Bellu Code, I want to exchange the approved code for credentials, so that I can use Bellu Intel on behalf of the user.

#### Acceptance Criteria

1. WHEN `POST /oauth/token` receives `grant_type=authorization_code`, THE Intel_Server SHALL verify that the code is unexpired and unused, that `redirect_uri` and `client_id` equal the stored values, and that SHA-256 of `code_verifier` encoded as base64url equals the stored challenge.
2. WHEN verification succeeds, THE Intel_Server SHALL mark the code used and SHALL create a Grant in one transaction.
3. WHEN a Grant is created, THE Intel_Server SHALL return `access_token`, `refresh_token`, `token_type=Bearer`, `expires_in`, `bskg_api_key`, `bskg_base_url` and `account` (email and name) in the response body with `Cache-Control: no-store`.
4. IF a code is presented a second time, THEN THE Intel_Server SHALL answer `invalid_grant` and SHALL revoke the Grant created by the first use.
5. IF verification fails for any reason, THEN THE Intel_Server SHALL answer `invalid_grant` with one fixed message.
6. THE Intel_Server SHALL set the Authorization_Code TTL to 60 seconds, the access token TTL to 900 seconds and the refresh token lifetime to 30 days.

### Requirement 4: Refresh token rotation

**User Story:** As a Bellu_Server, I want to renew my session safely, so that a stolen refresh token cannot be used for long.

#### Acceptance Criteria

1. WHEN `POST /oauth/token` receives `grant_type=refresh_token` with an unused, unexpired refresh token of an unrevoked Grant, THE Intel_Server SHALL return a new access token and a new refresh token, and SHALL mark the presented refresh token used.
2. IF a used refresh token is presented, THEN THE Intel_Server SHALL revoke the whole Grant and SHALL answer `invalid_grant`.
3. IF the Grant is revoked or the refresh token is expired, THEN THE Intel_Server SHALL answer `invalid_grant`.
4. THE Intel_Server SHALL NOT include `bskg_api_key` in a refresh response.

### Requirement 5: Device authorization grant

**User Story:** As a user of a remote server or a terminal, I want to approve sign-in with a short code on another device, so that sign-in works when no callback can reach the server.

#### Acceptance Criteria

1. WHEN `POST /oauth/device` receives a registered `client_id`, THE Intel_Server SHALL return `device_code`, `user_code`, `verification_uri`, `verification_uri_complete`, `expires_in=600` and `interval=5`.
2. THE Intel_Console SHALL provide a `/device` page where a signed-in user enters a User_Code, sees the Client name and Device_Name, and chooses Approve or Deny.
3. WHEN the Client polls `POST /oauth/token` with `grant_type=urn:ietf:params:oauth:grant-type:device_code`, THE Intel_Server SHALL answer `authorization_pending` until the user decides, `access_denied` after Deny, `expired_token` after expiry, and the Requirement 3.3 response once after Approve.
4. IF the Client polls before the current interval has passed, THEN THE Intel_Server SHALL answer `slow_down` and SHALL add 5 seconds to the interval of that Device_Code.
5. IF a Device_Code that was already redeemed is polled again, THEN THE Intel_Server SHALL answer `invalid_grant`.
6. IF a session posts 5 unknown User_Codes within 15 minutes, THEN THE Intel_Server SHALL answer HTTP 429 to further lookups from that session until the window ends.
7. THE Intel_Server SHALL accept a User_Code in any letter case and with or without the hyphen.

### Requirement 6: Install key issuance

**User Story:** As an Account owner, I want each install to get its own key, so that I can cut off one machine without affecting the others.

#### Acceptance Criteria

1. WHEN a Grant is created, THE Intel_Server SHALL obtain one Install_Key from BSKG, labelled with the Client name and Device_Name, and SHALL record the Grant against the Account.
2. THE Intel_Server SHALL store the Install_Key name and its last four characters, and SHALL NOT store the Install_Key itself.
3. IF BSKG cannot issue a key, THEN THE Intel_Server SHALL answer `server_error` and SHALL create no Grant.
4. WHEN a Grant is revoked, THE Intel_Server SHALL revoke its Install_Key at BSKG.
5. IF BSKG cannot revoke the Install_Key, THEN THE Intel_Server SHALL keep the revocation pending, retry it, and log the failure without the key.

### Requirement 7: Revocation

**User Story:** As a Bellu_Server, I want to disconnect and invalidate my credentials upstream, so that Disconnect really ends access.

#### Acceptance Criteria

1. WHEN `POST /oauth/revoke` receives a valid access token or refresh token of the Client, THE Intel_Server SHALL revoke the Grant, all its tokens and its Install_Key.
2. WHEN `POST /oauth/revoke` receives an unknown or already revoked token, THE Intel_Server SHALL answer HTTP 200.

### Requirement 8: Storage, expiry and abuse limits

**User Story:** As an operator, I want the OAuth tables to hold no usable secrets and to resist guessing, so that a database leak or a script cannot take over an account.

#### Acceptance Criteria

1. THE Intel_Server SHALL store only SHA-256 hashes of Authorization_Codes, Device_Codes, User_Codes, access tokens and refresh tokens.
2. THE Intel_Server SHALL generate codes and tokens from a cryptographic random source with at least 128 bits for Authorization_Codes, Device_Codes and tokens.
3. THE Intel_Server SHALL create the tables `oauth_clients`, `oauth_codes`, `oauth_device_codes`, `oauth_grants` and `oauth_tokens` in the migration `0003_oauth_server`, with a matching down migration.
4. IF a client IP creates more than 10 Device_Codes in 10 minutes, THEN THE Intel_Server SHALL answer HTTP 429 with `Retry-After`.
5. IF a Device_Code is polled more than 3 times within one interval, THEN THE Intel_Server SHALL answer `slow_down` without reading the database.
6. WHEN a code or token is expired for more than 24 hours, THE Intel_Server SHALL delete its row.
7. THE Intel_Server SHALL log grant creation, approval, denial and revocation with the Account id and Grant id, and SHALL NOT log codes, tokens, keys or verifiers.
8. WHERE the Intel_Server runs without a database, THE Intel_Server SHALL keep the same data in memory for development and tests.

### Requirement 9: Intel URL configuration

**User Story:** As a user, I want sign-in to work with no setup, and as an operator, I want to point it at another Intel deployment.

#### Acceptance Criteria

1. THE Bellu_Server SHALL use `https://intel.belluai.com` as the Intel_URL when no other value is set.
2. WHERE `intel.url` is set in the configuration file or `BELLU_INTEL_URL` is set in the environment, THE Bellu_Server SHALL use it, with the environment taking precedence.
3. IF the Intel_URL is not an https URL, and not an http URL with a loopback host, THEN THE Bellu_Server SHALL reject the configuration and name `intel.url` in the error.

### Requirement 10: Connect with a popup

**User Story:** As a desktop or web user, I want to click one button and approve in a window, so that I am connected in seconds.

#### Acceptance Criteria

1. WHEN `POST /api/intel/connect/start` is called, THE Bellu_Server SHALL create a PKCE S256 verifier and a random state, keep them in memory for 10 minutes, and return the authorize URL.
2. THE Bellu_Server SHALL build `redirect_uri` as a Loopback_Redirect using the port the server listens on, and SHALL include the Device_Name `Bellu Code on <hostname>` in the authorize URL.
3. IF the server is not reachable on a loopback address, THEN THE Bellu_Server SHALL answer HTTP 409 with code `callback_unreachable`.
4. WHEN `GET /api/intel/callback` receives a known, unexpired state and a code, THE Bellu_Server SHALL exchange the code at the Intel_Server with the stored verifier, store the Connection, delete the state, and answer a page that tells the user to close the window.
5. THE callback page SHALL post `{type: "bellu-intel-connected"}` to its opener with the Bellu_Server origin as the target origin, and SHALL then try to close itself.
6. IF the state is unknown, expired or already used, or the exchange fails, THEN THE Bellu_Server SHALL answer a fixed failure page that echoes neither the state nor the code.
7. THE callback route SHALL be public, and the state SHALL be its only credential.
8. WHEN a Connection is stored, THE Bellu_Server SHALL apply the Install_Key to the Graph_Mode client without a restart.

### Requirement 11: Connect with a device code

**User Story:** As a user of a remote server, I want to approve with a code, so that sign-in works when my browser cannot reach the server.

#### Acceptance Criteria

1. WHEN `POST /api/intel/device/start` is called, THE Bellu_Server SHALL request a Device_Code from the Intel_Server and return `userCode`, `verificationUri`, `verificationUriComplete`, `expiresIn` and `interval`, and SHALL keep the Device_Code private.
2. WHEN `POST /api/intel/device/poll` is called, THE Bellu_Server SHALL poll the Intel_Server no faster than the interval and return one of `pending`, `connected`, `denied` or `expired`.
3. WHEN the Intel_Server answers `slow_down`, THE Bellu_Server SHALL increase its interval by 5 seconds.
4. WHEN the poll yields credentials, THE Bellu_Server SHALL store the Connection as in Requirement 10.4 and 10.8.
5. WHEN a device flow is started while another is pending, THE Bellu_Server SHALL replace the pending flow.

### Requirement 12: Shared status

**User Story:** As a user with several clients, I want them all to show the same connection, so that I sign in once.

#### Acceptance Criteria

1. WHEN `GET /api/intel/status` is called, THE Bellu_Server SHALL return `connected`, `email`, `name`, `intelUrl`, `keyLast4` and `state` (`disconnected`, `connected`, or `revoked`).
2. THE Bellu_Server SHALL NOT return the Install_Key, the refresh token or any code in any response, log line or error.
3. THE Bellu_Server SHALL store the Install_Key in the Vault entry `cve/bskg_api_key`, and the refresh token and account details in Vault entries under `intel/`.
4. WHEN the Bellu_Server starts and a Connection exists, THE Bellu_Server SHALL apply the Install_Key without a network call.
5. WHEN the Connection has not been verified for 1 hour, THE Bellu_Server SHALL refresh it at the next status request, and IF the Intel_Server answers `invalid_grant`, THEN THE Bellu_Server SHALL clear the Connection and report `revoked`.
6. WHEN a Connection is stored and the CVE mode is `db` and Graph_Mode is available, THE Bellu_Server SHALL set the mode to `both` through the audited mode change with actor `intel-login`.

### Requirement 13: Disconnect

**User Story:** As a user, I want to disconnect and know the key no longer works.

#### Acceptance Criteria

1. WHEN `DELETE /api/intel/connection` is called, THE Bellu_Server SHALL revoke the Connection at the Intel_Server, delete the Vault entries and clear the key from the Graph_Mode client.
2. IF the Intel_Server is unreachable, THEN THE Bellu_Server SHALL still clear the Connection locally and return `upstreamRevoked: false`.
3. WHILE `BELLU_CVE_BSKG_API_KEY` is set, THE Bellu_Server SHALL keep using the environment key after Disconnect.

### Requirement 14: Web and desktop UI

**User Story:** As a Scanners page user, I want to connect from the banner, so that I do not need to edit config.

#### Acceptance Criteria

1. WHILE the status is `disconnected` or `revoked`, THE Bellu_App SHALL show in the Scanners banner a **Sign in to Bellu Intel** button and a **Use a code instead** link.
2. WHEN the user clicks **Sign in to Bellu Intel**, THE Bellu_App SHALL open the authorize URL in a popup and poll status every 2 seconds, and SHALL also treat a `bellu-intel-connected` message from the Bellu_Server origin as a cue to refresh status.
3. IF the popup is blocked or start answers `callback_unreachable`, THEN THE Bellu_App SHALL show the code flow.
4. WHEN the user clicks **Use a code instead**, THE Bellu_App SHALL show the User_Code, the verification link and a Cancel action, and SHALL poll until the result is `connected`, `denied` or `expired`.
5. WHILE the status is `connected`, THE Bellu_App SHALL show the account email and a **Disconnect** button, and SHALL NOT show the "No CVE database installed" warning.
6. IF a flow ends in `denied`, `expired` or an error, THEN THE Bellu_App SHALL show the reason and the sign-in button again.
7. THE Bellu_App SHALL use theme tokens only, with no inline `style` attributes and no hex colours.
8. THE Bellu_App SHALL call the new routes only through the generated client.

### Requirement 15: Command line

**User Story:** As a terminal user, I want to sign in from the CLI, so that I can connect a server without a browser on it.

#### Acceptance Criteria

1. WHEN `bellu intel login` runs, THE Bellu_CLI SHALL start a device flow on the running Bellu_Server, print the User_Code and verification URL, and poll until the result is final.
2. WHEN the result is `connected`, THE Bellu_CLI SHALL print the account email and exit 0.
3. IF the result is `denied` or `expired`, THEN THE Bellu_CLI SHALL print the reason and exit 1.
4. WHEN `bellu intel status` runs, THE Bellu_CLI SHALL print the state, the email and the last four characters of the key, and exit 0.
5. WHEN `bellu intel logout` runs, THE Bellu_CLI SHALL disconnect and print whether the key was revoked upstream.
6. IF no Bellu_Server is reachable, THEN THE Bellu_CLI SHALL print how to start one and exit 1.

### Requirement 16: Contract and repository rules

**User Story:** As a maintainer, I want the new routes to follow the repository's contract workflow.

#### Acceptance Criteria

1. THE Bellu_Server SHALL declare the new routes as contract operations so that `go run ./tools/openapigen` and `go run ./tools/clientgen` produce their client code.
2. THE new routes SHALL be listed in the route table, with only `GET /api/intel/callback` public.
3. THE change SHALL leave `go run ./tools/namecheck` passing.
4. THE change SHALL copy no source from `/home/ubuntu/bellucode`.
5. THE change SHALL leave `web/packages/client/src/gen` free of hand edits.
