# Implementation Plan: Onboarding and Vulnerability Sources

## Overview

Order: server foundations (setup state, config, resolver), the basic OSV source, scan pipeline integration, Own_Graph and setup HTTP ops with contract generation, removal of the `cve.bellu.dev` default, then the web app. Go property tests use `pgregory.net/rapid`; web property tests use `fast-check`. Every property test runs at least 100 iterations, lives in its own file, and carries the comment `Feature: onboarding-and-vuln-sources, Property N: <title>`. Tasks marked `*` are optional. All paths are relative to `/home/ubuntu/bellu-code-next`. Do not copy code from the old Bellu Code checkout and do not reference that path from any build file, import or comment. Never edit `web/packages/client/src/gen` by hand. New or modified UI uses theme tokens only (no `style=`, no hex literals) and reuses the shared hover class (`hover:bg-hover transition-colors duration-120`, as in `HEADER_ICON` in `shell/shell.tsx`).

## Tasks

- [x] 1. Server foundations
  - [x] 1.1 Add setup state migration and store
    - Create `internal/core/session/migrations/0018_setup_state.sql` with the single-row `setup_state` table from the design
    - Add a store in `internal/core/session` with `SetupState`, `SkipIntel`, `Finish`, `Dismiss`; reads never write
    - _Requirements: 2.4, 2.5, 5.10, 6.2_
  - [x] 1.2 Write property test for setup state persistence
    - File `internal/core/session/setup_state_property_test.go`
    - **Property 14: Setup_Progress survives restart**
    - **Validates: Requirements 2.4**
  - [x] 1.3 Add the `vuln` config section and extend URL validation
    - Add `Vuln` (`graph_url`, `online_lookups` as `*bool`, nil means on) next to `Intel` in `internal/core/config/config.go`; regenerate the schema with `schemagen`
    - Extend `config.ValidateBSKGURL`: at most 2048 characters, `https`, or `http` only on `localhost`, `127.0.0.0/8` and `::1` (`net.IP.IsLoopback`)
    - Update `cve.mirror_url` comment in `internal/config/cve.go` ("empty means no mirror")
    - _Requirements: 9.3, 11.6, 14.1_
  - [x] 1.4 Write property test for Own_Graph URL validation
    - File `internal/core/config/graph_url_property_test.go`
    - **Property 10: Own_Graph URL validation**
    - **Validates: Requirements 9.3**
  - [x] 1.5 Create `internal/vulnsource` with `Kind`, `Inputs`, `Resolve` and `Resolver`
    - `Kind.Label()` returns "Basic · OSV", "Full · Hosted", "Full · Self-hosted"
    - `Resolver.Active` reads inputs fresh on every call (Intel `connected`, `vuln.graph_url`, vault entry `vuln/own_graph_key`), so a change applies to every later lookup without a restart
    - Define `Package`, `Plan`, `EngineParams` and the `VulnSource` interface with `basicSource`, `hostedSource`, `selfHostedSource`
    - _Requirements: 8.1, 8.2, 8.3, 8.5, 8.6_
  - [x] 1.6 Write property test for resolver precedence
    - File `internal/vulnsource/resolve_property_test.go`
    - **Property 1: Resolver precedence**
    - **Validates: Requirements 5.10, 8.1, 8.2, 8.3, 8.6**

- [x] 2. Basic source (OSV.dev)
  - [x] 2.1 Create the OSV client and ecosystem table in `internal/vulnsource/osv`
    - `POST https://api.osv.dev/v1/querybatch` (chunks of 1000, follow `next_page_token`), `GET /v1/vulns/{id}` once per distinct id, id pattern check `^[A-Za-z0-9._:-]{1,128}$`
    - 10 s timeout per request, up to 3 attempts with 500 ms then 1 s delay, context-aware, 8 MiB response cap, no redirects, `User-Agent: bellu/<version>`
    - Strict response structs with no severity fields; the constructor takes no project, path or account argument
    - Purl type to OSV ecosystem table; add a test pinning it against `osv_ecosystem` in `bellu-scan/crates/bellu-scan-vuln/src/engine.rs`
    - Add `internal/vulnsource` to `httpAllowed` in `internal/archtest/archtest_test.go` with reason "OSV.dev lookups"
    - _Requirements: 10.2, 10.3, 10.5, 10.8, 12.5_
  - [x] 2.2 Write property test for bounded retries
    - File `internal/vulnsource/osv/retry_property_test.go`
    - **Property 7: Bounded retries**
    - **Validates: Requirements 10.5**
  - [x] 2.3 Write property test for unsupported ecosystems
    - File `internal/vulnsource/osv/ecosystem_property_test.go`
    - **Property 6: Unsupported ecosystems send nothing**
    - **Validates: Requirements 10.8**
  - [x] 2.4 Add the lookup cache and gap tables
    - Migration `internal/core/session/migrations/0019_vuln_lookup.sql` with `vuln_lookup_cache` and `vuln_gap`
    - `internal/vulnsource/cache.go`: get, upsert (replace same key and source), gap replace per asset; entries are never deleted on a source change
    - _Requirements: 8.5, 11.1, 11.2_
  - [x] 2.5 Create the `Checker` and the advisory-to-finding mapper
    - `Checker.Check(ctx, pkgs) Outcome` with the five-step algorithm in the design: unsupported ecosystem, fresh cache, online lookups off, OSV query, failure fallback to cache or Gap
    - Gap causes `timeout`, `connection_failure`, `osv_error`, `unsupported_ecosystem`, `network_unavailable`, `online_lookups_off`; each package ends in exactly one of Findings, Clean, Gaps
    - Mapper: severity `info`, `details.risk="unrated"`, `details.vuln_source="basic"`, `fixed_versions`, `fetched_at`, `from_cache`; no `cvss`, `cvss_vector`, `epss`, `kev`
    - _Requirements: 10.1, 10.4, 10.6, 10.7, 10.8, 10.9, 11.1, 11.2, 11.3, 11.6, 11.8, 11.9, 12.5_
  - [x] 2.6 Write property test for the cache model
    - File `internal/vulnsource/cache_model_property_test.go`; fake clock, scripted RoundTripper, temp SQLite
    - **Property 4: Cache model**
    - **Validates: Requirements 10.1, 10.4, 10.7, 11.1, 11.2, 11.3, 11.6, 11.8, 11.9**
  - [x] 2.7 Write property test for package accounting
    - File `internal/vulnsource/outcome_property_test.go`
    - **Property 5: Every package is accounted for, and gaps are never clean**
    - **Validates: Requirements 10.6, 10.8, 10.9**
  - [x] 2.8 Write property test for severity-free basic findings
    - File `internal/vulnsource/mapper_property_test.go`
    - **Property 9: Basic findings carry no severity data**
    - **Validates: Requirements 12.5**

- [x] 4. Scan pipeline integration
  - [x] 4.1 Add `VulnPlan` to `belluscan.Options` and apply it in `Coordinator.run`
    - Basic: drop the `vuln` engine, empty `BSKGURL`, `DisableOSVFallback=true`, keep the SBOM engine for `KindVulnerability` (check `EnginesForKinds`), remove `api.osv.dev` from the sandbox allow-list
    - Hosted and self-hosted: pass URL and key from the plan, `DisableOSVFallback=true`, cache home keyed by source; existing engine flags only
    - _Requirements: 8.1, 8.2, 8.3, 8.4, 10.3_
  - [x] 4.2 Add the basic path to `Adapter.applyReport` and persist gaps
    - Call `Checker.Check(report.Packages)` for `KindVulnerability`, emit findings (rule `vuln.advisory`) so `mapper.go` and the findings store are unchanged
    - Set `details.vuln_source` on every vulnerability finding from either path; replace `vuln_gap` rows per asset at the end of each run (for hosted/self_hosted derived in Go: when the vuln engine reports a graph failure, every package in `report.Packages` with no vulnerability finding in that run is a Gap with the mapped cause `graph_unreachable`, `graph_unauthorized`, `graph_rate_limited` or `graph_timeout`; no Gaps when the engine succeeds; per-finding `fetched_at` and any-age offline serving apply only to the basic source); one `ScannerError` warning "N packages could not be checked"; the scan still succeeds
    - _Requirements: 8.4, 10.9, 12.4, 12.5, 13.4_
  - [x] 4.3 Apply the self-hosted client to CVE detail views
    - On source change the resolver calls `cvesource.DB.SetBSKG` with an Own_Graph client when `self_hosted`, and re-applies the matching client otherwise
    - _Requirements: 8.2, 8.5_
  - [x] 4.4 Write property test for outbound request contents
    - File `internal/vulnsource/privacy_property_test.go`; covers recorded OSV requests and engine parameters
    - **Property 3: Outbound requests carry only package identity**
    - **Validates: Requirements 10.2, 11.5**
  - [x] 4.5 Write property test for failing full sources
    - File `internal/scanners/belluscan/full_source_failure_property_test.go`
    - **Property 8: A failing full source never falls back to OSV**
    - **Validates: Requirements 8.4**

- [x] 5. Own_Graph, setup service and HTTP ops
  - [x] 5.1 Create the Own_Graph service in `internal/vulnsource/owngraph.go`
    - Test: validate URL, then `bskg` search under a 10 s context, map to exactly one of `url_invalid`, `unreachable`, `timeout`, `key_rejected`, `incompatible_response` (`rate_limited` maps to `unreachable`), store nothing
    - Save: re-run the check server-side, write key to the credential store and URL to config, restore the first write if the second fails (`storage_failed`); Remove deletes both with the same rollback
    - Wrap the key in `config.Secret`; never log or return it
    - _Requirements: 9.2, 9.3, 9.4, 9.6, 9.8_
  - [x] 5.2 Write property test for Test result codes
    - File `internal/vulnsource/owngraph_test_property_test.go`
    - **Property 11: Test result is exactly one code**
    - **Validates: Requirements 9.2**
  - [x] 5.3 Write property test for key secrecy
    - File `internal/core/httpapi/owngraph_secret_property_test.go`; mirrors `intel_secret_property_test.go`
    - **Property 12: The Own_Graph key is never returned**
    - **Validates: Requirements 9.4**
  - [x] 5.4 Write property test for all-or-nothing storage
    - File `internal/vulnsource/owngraph_storage_property_test.go`; fake vault and config writer with injected failures
    - **Property 13: Own_Graph storage is all-or-nothing**
    - **Validates: Requirements 9.8**
  - [x] 5.5 Write property test for source changes
    - File `internal/vulnsource/source_sequence_property_test.go`
    - **Property 2: Source follows state changes**
    - **Validates: Requirements 8.5, 9.6**
  - [x] 5.6 Create the setup service
    - Derive step flags on every read: provider (`has_credentials` on any provider), intel (connected, Own_Graph configured, or skipped), project (open projects > 0); compute `done`, `Source`, `OnlineLookups`
    - `Finish` fails with a conflict when no provider is connected
    - _Requirements: 2.1, 2.2, 2.3, 2.5, 3.2, 4.4, 5.4, 5.10, 6.2, 6.6, 7.1_
  - [x] 5.7 Declare the HTTP ops in `internal/core/httpapi/setup.go` and `vulnsource.go`
    - `setup.status`, `setup.finish`, `setup.intel.skip`, `setup.dismiss`, `vuln.source`, `vuln.graph.get`, `vuln.graph.test`, `vuln.graph.save`, `vuln.graph.remove`, `vuln.gaps` with `declare(contract.Op{...})` in `init()` as in `intel.go`; error codes as in the design table; Own_Graph responses have no key field
    - _Requirements: 2.5, 2.6, 6.6, 8.6, 9.2, 9.3, 9.4, 9.6, 9.8, 10.6, 15.3_
  - [x] 5.8 Regenerate routes and the client
    - Run `go test ./internal/server/routes -run TestGenerate -update`, then `go run ./tools/openapigen`, then `go run ./tools/clientgen`; check `-check` mode passes for both; add thin web client wrappers only where generated operations are not enough
    - _Requirements: 15.3, 15.4_
  - [x] 5.9 Write HTTP tests for setup and vuln ops
    - Two clients against one server see the same Setup_Progress (Requirement 2.5); finish without provider returns 409; storage failure returns 500 `storage_failed`; Test and Save error codes
    - _Requirements: 2.5, 6.6, 9.2, 9.8_

- [x] 6. Remove the dead CVE download default
  - [x] 6.1 Remove `cveupdate.DefaultHost`
    - `cveupdate.New` returns `ErrNoMirror` when neither `MirrorURL` nor an explicit `Host` is set; `RunCLI` prints "no CVE mirror host is configured; set cve.mirror_url", exits non-zero, and dials nothing; explicit mirror behaviour is unchanged
    - Remove `cve.bellu.dev` from non-test Go code, docs and the web
    - _Requirements: 14.1, 14.4, 14.5_
  - [x] 6.2 Write tests for the no-mirror path
    - CLI test with a transport that fails on any request; installed database and Lookup_Cache untouched; explicit mirror still works
    - _Requirements: 14.1, 14.4, 14.5_

- [x] 7. Checkpoint - server side
  - Run `go vet ./...`, `go test ./...`, `go run ./tools/openapigen -check`, `go run ./tools/clientgen -check`, `go run ./tools/namecheck`. Ensure all tests pass, ask the user if questions arise.

- [x] 8. Web: setup logic, state and gate
  - [x] 8.1 Create `web/packages/app/src/setup/logic.ts`
    - Pure functions `gate`, `progress`, `nextStep`, `finishEnabled`, `scanOnFinish`, `cardVisible`
    - _Requirements: 1.2, 2.1, 2.2, 2.3, 3.2, 4.2, 5.1, 6.3, 6.4, 7.1, 7.5, 7.6_
  - [x] 8.2 Create `setup/state.ts` with `createSetupState(api)`
    - Load with a 10 s timeout, Retry, 2 s poll while Onboarding or the card is shown, refetch after any action; reads never write
    - _Requirements: 1.3, 1.4, 2.5, 2.6, 3.3, 3.4, 7.4_
  - [x] 8.3 Write property test for progress and next step
    - File `setup/progress.property.test.ts`
    - **Property 15: Progress count and next step**
    - **Validates: Requirements 3.2, 4.6, 5.7, 7.1, 7.2, 7.5, 7.6**
  - [x] 8.4 Write property test for the gate decision
    - File `setup/gate.property.test.ts`
    - **Property 16: Gate decision**
    - **Validates: Requirements 1.2, 2.1, 2.2, 2.3**
  - [x] 8.5 Write property test for Finish and scan-on-finish
    - File `setup/finish.property.test.ts`
    - **Property 17: Finish and scan-on-finish rules**
    - **Validates: Requirements 4.2, 5.1, 6.3, 6.4**
  - [x] 8.6 Create `setup/gate.tsx` and `setup/splash.tsx` and wrap the router in `app.tsx`
    - Splash shows only the logo mark from `ui/src/brand/logo/bellucode.svg`, centred on the theme background; error view with Retry that shows the Splash again; client uses an empty base URL so forwarded ports work
    - _Requirements: 1.1, 1.2, 1.3, 1.4, 2.6, 2.7, 15.1_

- [x] 9. Web: onboarding page
  - [x] 9.1 Extract `ProvidersPanel` from `settings/providers.tsx`
    - Settings page and onboarding step 1 render the same panel; behaviour of Settings unchanged
    - _Requirements: 4.1_
  - [x] 9.2 Add connection-form logic that clears secrets and keeps other fields after a failure
    - Pure function used by `ProvidersPanel`; show the failure reason next to the provider
    - _Requirements: 4.5_
  - [x] 9.3 Write property test for failed provider connections
    - File `settings/connection-form.property.test.ts`
    - **Property 18: Failed provider connection keeps non-secret input**
    - **Validates: Requirements 4.5**
  - [x] 9.4 Create `setup/onboarding.tsx` and `setup/skip-warning.tsx`
    - Header: logo, "Build Secure Projects" (primary text token), "Security-first code generation AI agent" (muted token)
    - Three steps with check marks and "N of 3"; step 1 "Required" label and Finish disabled with explanation text; step 2 Sign in, "Use your own graph" link and Skip, reusing `scanners/intel.ts` (popup, then device-code on block or `callback_unreachable`); skip warning with "Sign in" and "Skip anyway"; step 3 folder chooser (`projects/folder-browser.tsx`) with "Scan it now" checkbox (off, disabled until a project is chosen); Finish records finished, navigates Home, then starts the scan; error states for setup progress unavailable, folder errors, finish failure, scan start failure
    - _Requirements: 3.1, 3.2, 3.3, 3.4, 4.1, 4.2, 4.3, 4.4, 4.6, 5.1, 5.2, 5.3, 5.4, 5.5, 5.8, 5.9, 5.10, 6.1, 6.2, 6.3, 6.4, 6.5, 6.6, 6.7, 15.1, 15.2_
  - [x]* 9.5 Write example tests for the onboarding page
    - Header text and order; skip warning buttons; popup and device flow with `intel.test.ts` fakes; Finish error keeps the page and the button enabled
    - _Requirements: 3.1, 5.2, 5.3, 5.5, 5.8, 5.9, 5.10, 6.6_

- [x] 10. Web: Getting started card
  - [x] 10.1 Update `shell/nav-sidebar.tsx`
    - `GettingStarted` reads `SetupState`, shows "N of 3" and only the first unfinished step (provider, Sign in, Open a project), is hidden when not loaded or all done; Sign in starts the same flow as step 2; `AccountRow` shows the Intel email with `truncate` and a `title`
    - _Requirements: 7.1, 7.2, 7.3, 7.4, 7.5, 7.6, 7.7, 15.1, 15.2_
  - [x]* 10.2 Write example tests for the card
    - One case per step; hidden on load failure and when all done; email truncation class
    - _Requirements: 7.1, 7.2, 7.5, 7.6, 7.7_

- [x] 11. Web: Own_Graph dialog
  - [x] 11.1 Create `setup/own-graph-logic.ts` and `setup/own-graph-dialog.tsx`
    - URL field (max 2048), masked key field (max 256), Test, Save, deploy guide link; `saveEnabled` true only when the last successful Test matches the current pair and nothing is in flight; fixed failure sentence per code; keep inputs on failure; storage failure message
    - _Requirements: 9.1, 9.2, 9.5, 9.7, 9.8, 9.9, 15.1, 15.2_
  - [x] 11.2 Write property test for dialog button state
    - File `setup/own-graph-logic.property.test.ts`
    - **Property 19: Own_Graph dialog button state**
    - **Validates: Requirements 9.7, 9.9**
  - [x] 11.3 Open the dialog from onboarding step 2 and Settings
    - Step 2 stays unchanged until the dialog saves or closes; a successful save marks step 2 complete and updates "N of 3"; add a Settings entry to change or remove the graph
    - _Requirements: 5.6, 5.7, 9.6_

- [x] 12. Web: Basic source honesty
  - [x] 12.1 Create `scanners/source.ts` and `scanners/basic-banner.tsx`
    - Exact banner text; dismissal in `sessionStorage` key `bellu.basicBanner.dismissed`, shared by both pages; one summary line "Sign in to Bellu Intel for full results." shown whenever the source is `basic`, also after dismissal; hide within 2 s of a source change
    - _Requirements: 12.1, 12.2, 12.3, 12.6, 15.1_
  - [x] 12.2 Write property test for banner visibility
    - File `scanners/basic-banner.property.test.ts`
    - **Property 20: Basic banner visibility**
    - **Validates: Requirements 12.1, 12.2, 12.3, 12.6**
  - [x] 12.3 Remove the dead CVE path from the web and update existing tests
    - `scanners/cve.ts`: `describeCve` no longer returns "No CVE database installed" or any download prompt; Scanners page shows the source label and banner in the old warning slot while on `basic`; show the banner and summary line on Findings; update existing tests that assert the removed text (search `No CVE database installed` under `web/`)
    - _Requirements: 12.1, 12.6, 14.2, 14.3_

- [x] 13. Web: Finding card and cache age
  - [x] 13.1 Create `lib/cache-age.ts` with `formatAge`
    - "Updated just now", "Updated Nm ago", "Updated Nh ago", "Updated Nd ago", rounded down
    - _Requirements: 11.4_
  - [x] 13.2 Write property test for cache age text
    - File `lib/cache-age.property.test.ts`
    - **Property 25: Cache age text**
    - **Validates: Requirements 11.4**
  - [x] 13.3 Create `findings/finding-card-logic.ts`
    - `lowestFixed`, view model with description (max 200) and risk reason (max 140), basic findings show label "Basic", risk "Unrated" and no severity, CVSS or EPSS, collapsed details limited to fields present, source label from the finding's own `vuln_source`
    - _Requirements: 12.4, 13.1, 13.2, 13.3, 13.4, 13.5_
  - [x] 13.4 Write property test for basic finding view
    - File `findings/basic-view.property.test.ts`
    - **Property 21: Basic finding view hides severity**
    - **Validates: Requirements 12.4, 13.1**
  - [x]* 13.5 Write property test for card text limits and details
    - File `findings/card-limits.property.test.ts`
    - **Property 22: Card text limits and details**
    - **Validates: Requirements 13.1, 13.3**
  - [x] 13.6 Write property test for the lowest fixed version
    - File `findings/lowest-fixed.property.test.ts`
    - **Property 23: Lowest fixed version above installed**
    - **Validates: Requirements 13.2, 13.5**
  - [x]* 13.7 Write property test for the card source label
    - File `findings/source-label.property.test.ts`
    - **Property 24: Card source label comes from the finding**
    - **Validates: Requirements 13.4**
  - [x] 13.8 Create `findings/finding-card.tsx` and use it in the Findings page
    - What, risk and fix shown without interaction; collapsible details; "Upgrade to x.y.z" with a Fix button using the existing `launchFix`, disabled until the upgrade ends; error message with the button re-enabled on failure; "No fix available yet" without the button; cache age line for cached results
    - _Requirements: 11.4, 13.1, 13.2, 13.3, 13.4, 13.5, 13.6, 13.7, 15.1, 15.2_

- [x] 14. Web: Online lookups setting
  - [x] 14.1 Add the toggle to `settings/general.tsx`
    - Writes `vuln.online_lookups` through `config.update`; description states only package names, versions and ecosystems are sent and source code and file paths are never sent
    - _Requirements: 11.6, 11.7_

- [x] 15. Repository guard tests
  - [x] 15.1 Add guard tests
    - No `style=` attribute or hex colour literal in new or modified TSX and CSS files of this feature; no file references the old Bellu Code checkout; `No CVE database installed` and `cve.bellu.dev` absent from `web/` and non-test Go code; `git diff` under `web/packages/client/src/gen` is empty after regeneration
    - _Requirements: 14.1, 14.2, 15.1, 15.3, 15.4, 15.6_

- [x] 16. Checkpoint - web side
  - Run the web test suite and typecheck in `web/`. Ensure all tests pass, ask the user if questions arise.

- [x] 17. Final checkpoint - repository checks
  - Run `go vet ./...`, `go test ./...`, `go run ./tools/openapigen -check`, `go run ./tools/clientgen -check`, `go run ./tools/namecheck` and the web tests. Ensure all tests pass, ask the user if questions arise.
  - _Requirements: 15.3, 15.4, 15.5_

## Notes

- Tasks marked `*` are optional and can be skipped for a faster first version.
- Open questions in the design should be settled before the matching tasks: BSKG key registration for hosted lookups (task 4.1), unrated severity versus `info` plus `details.risk` (task 2.5), fixed-version ordering (task 13.3), and the Splash asset (task 8.6).
- Each property test sits right after the code it tests; property tests validate universal properties and example tests cover specific flows.
- Rust bellu-scan engine is not changed; full-source Gaps are derived in Go and stale-cache serving applies to the basic source only.
- Generated files under `web/packages/client/src/gen` come only from `openapigen` and `clientgen`.

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "tasks": ["1.1", "1.3", "2.1", "6.1", "8.1", "13.1", "13.3"] },
    { "id": 1, "tasks": ["1.2", "1.4", "1.5", "2.2", "2.3", "2.4", "6.2", "8.3", "8.4", "8.5", "9.1", "13.2", "13.4", "13.5", "13.6", "13.7"] },
    { "id": 2, "tasks": ["1.6", "2.5", "5.1", "5.6", "8.2", "9.2"] },
    { "id": 3, "tasks": ["2.6", "2.7", "2.8", "4.1", "5.2", "5.4", "5.5", "5.7", "9.3"] },
    { "id": 4, "tasks": ["4.2", "4.3", "5.3", "5.8"] },
    { "id": 5, "tasks": ["4.4", "4.5", "5.9", "8.6", "11.1", "12.1"] },
    { "id": 6, "tasks": ["9.4", "10.1", "11.2", "12.2", "12.3", "14.1"] },
    { "id": 7, "tasks": ["9.5", "10.2", "11.3", "13.8"] },
    { "id": 8, "tasks": ["15.1"] }
  ]
}
```
