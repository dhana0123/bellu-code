# Requirements Document

## Introduction

Open-source developers get broken or empty vulnerability results unless they connect to a Bellu graph. The current default CVE host `cve.bellu.dev` (`internal/cveupdate/client.go`) does not exist, and the Scanners page ends in a "No CVE database installed" dead end (`web/packages/app/src/scanners/cve.ts`). The sidebar Getting started card in `shell/nav-sidebar.tsx` shows a hardcoded "1/3".

This feature adds a first-run onboarding page, a real Getting started card, three automatically chosen vulnerability sources (OSV.dev Basic, Bellu Intel hosted, self-hosted Bellu Graph), honest Basic-mode labelling, plain-language findings, and removes the dead CVE download path from the default flow.

**Scope note:** For the hosted and self-hosted sources, cache age display and serving entries of any age while offline depend on the existing scanner engine and are best effort; they are fully guaranteed for the basic source.

It builds on the done spec `bellu-intel-login` (sign-in, `/api/intel/*`, `internal/intellogin`, `IntelBanner`, vault entry `cve/bskg_api_key`). Intel-side rate limiting is a dependency, not part of this spec.

Out of scope: "Used in your code" reachability, Bellu Graph production deploy, enabling `BSKG_ALLOW_KEY_REGISTRATION`.

## Glossary

- **Bellu_App**: The SolidJS web app in `web/packages/app`, used in a browser, the desktop app, or over a forwarded port.
- **Bellu_Server**: The `bellu serve` Go process.
- **Splash**: The first screen on app load, showing only the Bellu logo mark.
- **Onboarding_Page**: The first-run page with three steps: provider, Bellu Intel, project.
- **Getting_Started_Card**: The sidebar card above the account row.
- **Setup_Progress**: The server-reported completion of the three steps (provider connected, Intel signed in or skipped, project opened).
- **Vuln_Source**: One of `basic` (OSV.dev), `hosted` (Bellu Intel graph), `self_hosted` (user's own Bellu Graph).
- **Source_Resolver**: The Bellu_Server component that picks the Vuln_Source for a lookup.
- **Own_Graph**: A Bellu Graph the user runs, configured by a URL and an API key.
- **Lookup_Cache**: The local store of vulnerability lookup results, keyed by ecosystem, package name and version.
- **Online_Lookups_Setting**: A Bellu_Server setting that enables or disables network vulnerability lookups.
- **Basic_Finding**: A finding produced by the `basic` Vuln_Source.
- **Basic_Banner**: The dismissible notice on the Findings and Scanners pages while the active Vuln_Source is `basic`.
- **Finding_Card**: The plain-language view of one finding.

- **Gap**: A package that could not be checked, reported with a cause.
- **CVE_Mirror_Host**: A host explicitly configured as `cve.mirror_url` for CVE database downloads.
- **Home**: The main landing page of the Bellu_App shown after setup.

## Requirements

### Requirement 1: Splash screen

**User Story:** As a user, I want a clean loading screen, so that the app feels polished while it starts.

#### Acceptance Criteria

1. WHEN the Bellu_App starts loading, THE Bellu_App SHALL display the Splash within 500 ms, containing only the Bellu logo mark (the existing loader look) centred horizontally and vertically in the viewport on the dark theme background, with no text, buttons or progress indicators.
2. WHEN the Bellu_App receives the setup state from the Bellu_Server, THE Bellu_App SHALL, within 200 ms, replace the Splash with the Onboarding_Page if Requirement 2 requires onboarding, or with Home otherwise.
3. IF the Bellu_App has not received the setup state within 10 seconds of starting to load, or the setup state request fails, THEN THE Bellu_App SHALL replace the Splash with an error view that states the setup state could not be loaded and offers a Retry action, and SHALL NOT show the Onboarding_Page or Home.
4. WHEN the user chooses Retry on the error view, THE Bellu_App SHALL show the Splash again and repeat the setup state request.

### Requirement 2: Onboarding trigger

**User Story:** As a new user, I want guided setup on first run, so that I reach a working state without reading docs.

#### Acceptance Criteria

1. WHILE no provider is connected, THE Bellu_App SHALL show the Onboarding_Page instead of Home on every load, including after the user previously finished or dismissed the Onboarding_Page.
2. WHEN at least one provider is connected and the Bellu_Server reports onboarding as finished or dismissed, THE Bellu_App SHALL show Home on every later load.
3. WHEN at least one provider is connected and the Bellu_Server reports onboarding as neither finished nor dismissed, THE Bellu_App SHALL show the Onboarding_Page.
4. THE Bellu_Server SHALL persist Setup_Progress, including the finished or dismissed state, across Bellu_Server restarts.
5. WHEN a client changes Setup_Progress, THE Bellu_Server SHALL return the changed state to any other web, desktop or remote client of the same Bellu_Server on that client's next load or state request.
6. IF the Bellu_App cannot load Setup_Progress from the Bellu_Server within 10 seconds or receives an error, THEN THE Bellu_App SHALL replace the Splash with an error state that has a Retry action, SHALL NOT show Home or the Onboarding_Page, and SHALL NOT change the stored Setup_Progress.
7. WHEN the Bellu_App is reached over a forwarded port on a remote host, THE Onboarding_Page SHALL complete all three steps using only the origin the browser loaded the Bellu_App from, with no step depending on a loopback address of the client machine.

### Requirement 3: Onboarding layout and progress

**User Story:** As a new user, I want to see how far along setup is, so that I know what remains.

#### Acceptance Criteria

1. WHEN the Onboarding_Page is displayed, THE Onboarding_Page SHALL show, horizontally centred and in this top-to-bottom order, the Bellu logo, the tagline "Build Secure Projects" and the subtitle "Security-first code generation AI agent", with the subtitle in the muted text colour token and the tagline in the primary text colour token.
2. WHEN the Onboarding_Page is displayed, THE Onboarding_Page SHALL list exactly three steps in the order "Connect a provider", "Bellu Intel · Security knowledge graph" and "Open a project", show a check mark on each step that Setup_Progress reports as completed or skipped, show no check mark on any other step, and show a progress label of the form "N of 3", where N is the integer count (0 to 3) of steps that Setup_Progress reports as completed or skipped.
3. WHEN Setup_Progress reports that a step has changed to completed or skipped, THE Onboarding_Page SHALL update that step's check mark and the progress label within 1 second, without a page reload and without losing input already entered in other steps.
4. IF Setup_Progress cannot be loaded from the Bellu_Server, THEN THE Onboarding_Page SHALL show the logo, tagline and subtitle, show an error indicating that setup progress is unavailable together with a Retry action, show no check marks and no progress label, and keep the Finish action disabled until Setup_Progress loads.

### Requirement 4: Provider step

**User Story:** As a new user, I want to connect a provider inside onboarding, so that the agent can work.

#### Acceptance Criteria

1. THE Onboarding_Page SHALL present step 1 "Connect a provider" with the same provider list and connection methods that Settings offers, rendered inline on the Onboarding_Page without navigating away or opening a separate page.
2. WHILE no provider is connected, THE Onboarding_Page SHALL show a "Required" label on step 1 and SHALL disable the Finish action.
3. WHILE the Finish action is disabled because no provider is connected, THE Onboarding_Page SHALL show text next to the Finish action stating that a provider must be connected first.
4. WHEN the Bellu_Server confirms that a provider connection succeeded, THE Onboarding_Page SHALL mark step 1 complete, remove the "Required" label, and enable the Finish action within 2 seconds, without a page reload.
5. IF a provider connection attempt fails, THEN THE Onboarding_Page SHALL show an error message indicating the failure reason next to the provider, keep step 1 incomplete, keep the Finish action disabled, and keep the values the user entered in the connection fields, except secret values, which SHALL be cleared.
6. WHEN the last connected provider is disconnected from the Onboarding_Page, THE Onboarding_Page SHALL mark step 1 incomplete, show the "Required" label, and disable the Finish action.

### Requirement 5: Bellu Intel step

**User Story:** As a new user, I want to sign in to Bellu Intel in one click, so that I get full vulnerability results.

#### Acceptance Criteria

1. THE Onboarding_Page SHALL present step 2 "Bellu Intel · Security knowledge graph" with a Sign in button, a "Use your own graph" link and a Skip button, and SHALL NOT disable the Finish action while step 2 is incomplete.
2. WHEN the user chooses Sign in, THE Bellu_App SHALL start the existing Intel popup flow from that single click, without requiring any other input before the popup opens.
3. WHEN the Intel popup is blocked by the browser, or the Bellu_Server answers `callback_unreachable`, THE Bellu_App SHALL start the existing device-code flow and display the code and verification address the user must use.
4. WHEN Intel sign-in succeeds, THE Onboarding_Page SHALL mark step 2 complete, update the check mark and the "N of 3" progress label without a page reload, and the Bellu_Server SHALL persist the change in Setup_Progress.
5. IF Intel sign-in fails, is cancelled by the user, or the device code expires, THEN THE Onboarding_Page SHALL keep step 2 incomplete, show an error message indicating the cause, and keep the Sign in button, the "Use your own graph" link and the Skip button enabled so the user can retry.
6. WHEN the user chooses "Use your own graph", THE Bellu_App SHALL open the Own_Graph dialog of Requirement 9 and SHALL leave step 2 unchanged until the dialog saves a configuration or is closed.
7. WHEN the Own_Graph dialog saves a configuration successfully from the Onboarding_Page, THE Onboarding_Page SHALL mark step 2 complete and update the "N of 3" progress label without a page reload.
8. WHEN the user chooses Skip, THE Onboarding_Page SHALL show a warning stating that without Bellu Intel only basic warnings appear, that many vulnerabilities will not be found, and that exploited-CVE data, risk ranking and fix guidance are missing, with the buttons "Sign in" and "Skip anyway", and SHALL leave step 2 unchanged until the user chooses one of the two buttons.
9. WHEN the user chooses "Sign in" in the skip warning, THE Bellu_App SHALL close the warning and start the sign-in flow of criteria 2 and 3.
10. WHEN the user chooses "Skip anyway", THE Onboarding_Page SHALL close the warning, mark step 2 as skipped and count it as done in the "N of 3" progress label, THE Bellu_Server SHALL persist the skipped state in Setup_Progress, and THE Bellu_Server SHALL keep the Vuln_Source at `basic` unless an Own_Graph is configured.

### Requirement 6: Project step and finish

**User Story:** As a new user, I want to open my first project during setup, so that I can start right away.

#### Acceptance Criteria

1. THE Onboarding_Page SHALL present step 3 "Open a project" with a folder chooser and an optional "Scan it now" checkbox that is unchecked by default and disabled while no project is chosen.
2. WHEN the user chooses Finish with a provider connected, regardless of whether step 2 is complete, skipped or unstarted and whether step 3 is complete, THE Bellu_App SHALL ask the Bellu_Server to record onboarding as finished and, once the Bellu_Server confirms, navigate to Home within 2 seconds of the confirmation.
3. WHEN the Bellu_App navigates to Home after Finish with a project chosen and "Scan it now" selected, THE Bellu_App SHALL start a scan of that project within 5 seconds of Home being shown.
4. WHEN the user chooses Finish with no project chosen, THE Bellu_App SHALL navigate to Home without starting a scan, regardless of the "Scan it now" state.
5. IF the folder chosen in the folder chooser does not exist or is not a readable directory, THEN THE Onboarding_Page SHALL show an error message indicating the folder cannot be opened, keep step 3 incomplete, and keep any previously chosen project unchanged.
6. IF the Bellu_Server fails to record onboarding as finished, THEN THE Onboarding_Page SHALL remain displayed, show an error message indicating setup could not be saved, and keep the Finish action enabled for retry.
7. IF the scan requested by "Scan it now" fails to start, THEN THE Bellu_App SHALL remain on Home and show an error message indicating the scan did not start, with the project still open.

### Requirement 7: Getting started card

**User Story:** As a user, I want the sidebar to show my real setup progress, so that I can finish setup later.

#### Acceptance Criteria

1. WHEN the Bellu_App has loaded Setup_Progress, THE Getting_Started_Card SHALL show a progress label of the form "N of 3", where N is the number of steps that Setup_Progress reports as complete or skipped (0 to 3), and SHALL show only the first unfinished step in the order provider, Bellu Intel, project.
2. WHEN a provider is connected and Intel is neither signed in nor skipped, THE Getting_Started_Card SHALL show the step "Bellu Intel · Security knowledge graph" with a Sign in button.
3. WHEN the user chooses the Sign in button on the Getting_Started_Card, THE Bellu_App SHALL start the same Intel sign-in flow as the Onboarding_Page step 2 (Requirement 5, criterion 2).
4. WHEN Setup_Progress changes, THE Getting_Started_Card SHALL update the progress label and the shown step within 1 second and without a page reload.
5. WHEN all three steps are complete or skipped, THE Getting_Started_Card SHALL be hidden.
6. IF Setup_Progress cannot be loaded from the Bellu_Server, THEN THE Getting_Started_Card SHALL be hidden and SHALL NOT show a progress label.
7. WHILE Intel is signed in, THE account row SHALL show the Intel account email, truncated with an ellipsis when it does not fit the row width.

### Requirement 8: Source selection

**User Story:** As a user, I want Bellu to pick the best vulnerability source automatically, so that I do not configure it.

#### Acceptance Criteria

1. WHILE a valid Intel sign-in exists, THE Source_Resolver SHALL select `hosted`, whether or not an Own_Graph is configured.
2. WHILE no valid Intel sign-in exists and an Own_Graph with both a stored URL and a stored API key is configured, THE Source_Resolver SHALL select `self_hosted`.
3. WHILE no valid Intel sign-in exists and no Own_Graph with both a stored URL and a stored API key is configured, THE Source_Resolver SHALL select `basic`.
4. IF the selected `hosted` or `self_hosted` graph fails a lookup (no connection, no response within 10 seconds, rejected credentials, or a non-success response), THEN THE Source_Resolver SHALL report the failure to the caller with the source label ("Full · Hosted" or "Full · Self-hosted") and the failure cause, answer from the Lookup_Cache for each package that has an entry, report a Gap with the cause for each package that has no entry, and send no request to OSV.dev for that lookup.
5. WHEN Intel sign-in, Intel sign-out, Own_Graph save, or Own_Graph removal occurs, THE Source_Resolver SHALL apply the newly resolved Vuln_Source to every lookup that starts after the change, without restarting the Bellu_Server and without deleting existing Lookup_Cache entries.
6. WHEN a client requests the setup or source status, THE Bellu_Server SHALL return the active Vuln_Source (`basic`, `hosted` or `self_hosted`) and its label ("Basic · OSV", "Full · Hosted" or "Full · Self-hosted") through the API and the generated client.

### Requirement 9: Own graph dialog

**User Story:** As a team running Bellu Graph, I want to connect it with a URL and key, so that scans use our data.

#### Acceptance Criteria

1. THE Own_Graph dialog SHALL contain a URL field accepting up to 2048 characters, an API key field accepting up to 256 characters that masks the entered value, a Test button, a Save button and a link to the deploy guide in the Bellu Graph repository.
2. WHEN the user chooses Test with both fields non-empty, THE Bellu_Server SHALL validate the URL and key against the graph within 10 seconds, store nothing, and return either success or a failure carrying exactly one of the codes `url_invalid`, `unreachable`, `timeout`, `key_rejected` or `incompatible_response`.
3. IF the URL is not https, and is not http on a loopback host (`localhost`, an address in `127.0.0.0/8`, or `::1`), or exceeds 2048 characters, THEN THE Bellu_Server SHALL reject it with a validation error and the failure code `url_invalid`, without sending any request to the URL.
4. WHEN the user chooses Save after a successful Test of the same URL and key, THE Bellu_Server SHALL store the URL in configuration and the API key in the vault, and SHALL NOT return the key in any later response, including configuration reads, Test responses and error responses.
5. IF a Test fails, THEN THE Own_Graph dialog SHALL show a failure reason matching the returned code, keep the Save button disabled, and keep the entered URL and key in the fields.
6. WHEN the user removes the Own_Graph, THE Bellu_Server SHALL delete both the stored key and the stored URL, so that the Source_Resolver no longer selects `self_hosted`.
7. WHEN the user edits the URL or the API key after a successful Test, THE Own_Graph dialog SHALL disable the Save button until a new Test of the edited values succeeds.
8. IF storing the URL or the key fails during Save or removal, THEN THE Bellu_Server SHALL return an error response, leave the previously stored URL and key unchanged, and THE Own_Graph dialog SHALL show an error indicating that the change was not saved.
9. WHILE a Test request is in progress, THE Own_Graph dialog SHALL disable the Test and Save buttons.

### Requirement 10: Basic source (OSV.dev)

**User Story:** As a user who has not signed in, I want some vulnerability results without a download, so that scans are still useful.

#### Acceptance Criteria

1. WHILE the Vuln_Source is `basic` and the Online_Lookups_Setting is on, THE Bellu_Server SHALL query the OSV.dev API for each package in the scan that has no Lookup_Cache entry younger than 24 hours.
2. THE Bellu_Server SHALL include in each OSV.dev request only the package name, the package version and the OSV ecosystem name, and SHALL NOT include file paths, project names, source code, or user or account identifiers.
3. THE Bellu_Server SHALL NOT download a vulnerability database for the `basic` source.
4. WHEN OSV.dev answers a package query with zero vulnerabilities, THE Bellu_Server SHALL record the package as checked with no findings and store that result in the Lookup_Cache.
5. IF a package query to OSV.dev receives no complete response within 10 seconds, fails to connect, or returns an error response, THEN THE Bellu_Server SHALL retry it up to 2 more times with a delay between attempts, and SHALL treat OSV.dev as unreachable for that package if all 3 attempts fail.
6. IF OSV.dev is unreachable for a package and the Lookup_Cache has no entry for it, THEN THE Bellu_Server SHALL mark that package as not checked, report a Gap that names the package, version, ecosystem and the cause (timeout, connection failure, or OSV.dev error), and SHALL NOT report that package as clean.
7. IF OSV.dev is unreachable for a package and the Lookup_Cache has an entry of any age for it, THEN THE Bellu_Server SHALL answer from that entry and report its age, as in Requirement 11 criterion 3.
8. IF a package has an ecosystem that OSV.dev does not support, THEN THE Bellu_Server SHALL mark the package as not checked and report a Gap with the cause "unsupported ecosystem", without sending a request.
9. IF some packages in a scan are checked and others are not, THEN THE Bellu_Server SHALL return the findings for the checked packages together with the Gaps for the unchecked ones, and SHALL keep the scan result instead of failing the whole scan.

### Requirement 11: Lookup cache and privacy

**User Story:** As a user, I want fast, offline-friendly and private lookups, so that scans do not leak my code.

#### Acceptance Criteria

1. WHEN a vulnerability lookup for a package succeeds, THE Bellu_Server SHALL store the result in the Lookup_Cache under the key of ecosystem, package name and version, with the fetch time and the Vuln_Source that produced it, replacing any existing entry with the same key and Vuln_Source, and SHALL NOT store the result of a failed lookup.
2. WHILE a Lookup_Cache entry for the requested key was produced by the active Vuln_Source and is younger than 24 hours (86,400 seconds), THE Bellu_Server SHALL answer from the entry without a network call.
3. IF the network is unavailable (a lookup request fails to connect or receives no response within 10 seconds) and a Lookup_Cache entry exists for the requested key, THEN THE Bellu_Server SHALL answer from the entry regardless of its age and report the entry's age with the answer.
4. WHEN a result is served from the Lookup_Cache, THE Bellu_App SHALL show its age, rounded down to whole units, as "Updated just now" for under 1 minute, "Updated Nm ago" for 1 to 59 minutes, "Updated Nh ago" for 1 to 23 hours, and "Updated Nd ago" for 24 hours or more.
5. THE Bellu_Server SHALL include in any vulnerability lookup request only the package name, version and ecosystem of each package, plus the credential required by the `hosted` or `self_hosted` Vuln_Source, and SHALL NOT include source code, file paths, project names or user identifiers in the request.
6. WHILE the Online_Lookups_Setting is off, THE Bellu_Server SHALL make no network vulnerability lookups and SHALL answer from the Lookup_Cache regardless of entry age; the Online_Lookups_Setting SHALL default to on.
7. THE Bellu_App SHALL show the Online_Lookups_Setting in Settings as an on/off toggle with a description stating that only package names, versions and ecosystems are sent, and that source code and file paths are never sent.
8. IF the network is unavailable and the Lookup_Cache has no entry for the requested key, THEN THE Bellu_Server SHALL report a Gap for that package with the cause "network unavailable" instead of an empty clean result.
9. IF the Online_Lookups_Setting is off and the Lookup_Cache has no entry for the requested key, THEN THE Bellu_Server SHALL report a Gap for that package with the cause "online lookups off" instead of an empty clean result.

### Requirement 12: Basic-mode honesty

**User Story:** As a user, I want to know when results are incomplete, so that I do not assume the project is safe.

#### Acceptance Criteria

1. WHILE the Vuln_Source is `basic`, THE Bellu_App SHALL show the Basic_Banner on the Findings page and on the Scanners page, whether or not any findings exist, with the exact text "Basic scan: only known package warnings from OSV. Results are incomplete. Sign in to Bellu Intel for full results."
2. WHEN the user dismisses the Basic_Banner on either page, THE Bellu_App SHALL hide it on both pages until the browser tab or desktop window is closed, and SHALL show it again when the Bellu_App is next opened in a new tab or window while the Vuln_Source is still `basic`.
3. WHEN the Vuln_Source changes from `basic` to `hosted` or `self_hosted`, THE Bellu_App SHALL hide the Basic_Banner within 2 seconds of the Bellu_App receiving the new active Vuln_Source.
4. THE Bellu_App SHALL show on each Basic_Finding the label "Basic" and the risk value "Unrated", and SHALL NOT show a severity level, CVSS score or EPSS score on it.
5. THE Bellu_Server SHALL NOT assign a severity level, CVSS score or EPSS score to a Basic_Finding, and SHALL NOT pass through any severity or score value returned by OSV.dev.
6. WHILE the Vuln_Source is `basic`, THE Bellu_App SHALL show exactly one summary line about full results per page, containing the text "Sign in to Bellu Intel for full results.", SHALL NOT show any sign-in or upgrade prompt on an individual Basic_Finding, and SHALL keep the summary line visible after the Basic_Banner is dismissed.

### Requirement 13: Plain-language findings

**User Story:** As a developer, I want findings in plain words with a clear fix, so that I can act without security expertise.

#### Acceptance Criteria

1. THE Finding_Card SHALL show, without user interaction, what is wrong (a plain-language description of at most 200 characters), the risk (a rating followed by a single-line reason of at most 140 characters) and the fix; for a Basic_Finding the rating SHALL be "Unrated" and the reason SHALL state that the basic source gives no severity score.
2. WHERE a fixed version is known, THE Finding_Card SHALL show the fix as "Upgrade to x.y.z" with a Fix button, where x.y.z is the lowest known fixed version that is greater than the installed version.
3. THE Finding_Card SHALL hide CVE identifiers, CVSS score and vector, and EPSS score in a collapsed section by default, SHALL let the user expand and collapse the section, and SHALL omit any detail the Vuln_Source did not provide.
4. THE Finding_Card SHALL show, in the collapsed state, the source label "Basic · OSV", "Full · Hosted" or "Full · Self-hosted" matching the Vuln_Source that produced the finding, not the currently active Vuln_Source.
5. IF no fixed version is known, THEN THE Finding_Card SHALL show "No fix available yet" in place of the fix and SHALL NOT show the Fix button.
6. WHEN the user chooses the Fix button, THE Bellu_App SHALL start the existing agent fix flow (the Findings "Fix" launcher) for the upgrade to the version shown in the Finding_Card and SHALL disable the Fix button until the upgrade ends.
7. IF the upgrade started from the Fix button fails, THEN THE Finding_Card SHALL show an error message stating the cause, re-enable the Fix button, and leave the finding listed.

### Requirement 14: Remove the dead CVE download path

**User Story:** As a user, I want no dead ends, so that setup never asks me for something that cannot work.

#### Acceptance Criteria

1. THE Bellu_Server SHALL NOT define `cve.bellu.dev` or any other built-in value as a default CVE_Mirror_Host, and SHALL make zero network requests to `cve.bellu.dev` unless a user has configured it explicitly as the CVE_Mirror_Host.
2. WHILE no CVE_Mirror_Host is configured, THE Bellu_App SHALL NOT display the text "No CVE database installed" or any prompt to download or install a CVE database on any page, including Onboarding_Page, Home, Findings and Scanners.
3. WHILE no Own_Graph is configured and Intel is signed out, THE Bellu_App SHALL show on the Scanners page the Basic source status (the source label "Basic · OSV" and the Basic_Banner of Requirement 12) in the place where the CVE database warning was shown.
4. WHERE a user has configured a CVE_Mirror_Host explicitly, THE Bellu_Server SHALL continue to support the existing database update commands against that host, with the same inputs, outputs and exit behaviour as before this change.
5. IF a database update command is run while no CVE_Mirror_Host is configured, THEN THE Bellu_Server SHALL make no network request, leave any installed database and the Lookup_Cache unchanged, and fail with a non-zero exit and an error message indicating that no CVE mirror host is configured.

### Requirement 15: Build and design constraints

**User Story:** As a maintainer, I want the change to follow repo rules, so that CI stays green.

#### Acceptance Criteria

1. THE Bellu_App SHALL style every new or modified UI element in this feature using theme tokens only, with 0 inline `style=` attributes and 0 hex colour literals in new or modified TSX and CSS files.
2. THE Bellu_App SHALL give every new interactive element the same hover style that the session dock and composer menus use, by reusing that shared style, and SHALL NOT define a new hover colour, background or accent for these elements.
3. WHEN an API route, request schema or response schema changes, THE build SHALL regenerate the files under `web/packages/client/src/gen` by running `go run ./tools/openapigen` and then `go run ./tools/clientgen`, and both commands SHALL exit with status 0.
4. IF regenerating `web/packages/client/src/gen` produces a diff against the committed files, or any committed file under `gen` was changed by hand, THEN THE CI SHALL fail the build and report the differing files.
5. WHEN the change is complete, THE CI SHALL run `go run ./tools/namecheck`, and the command SHALL exit with status 0.
6. THE implementation SHALL NOT copy code from the old Bellu Code checkout, and no build file, import or reference SHALL point to that path.
