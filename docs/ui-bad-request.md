# Browser "Bad Request" on session creation

Task 3.1 of `bellu-app-ui-rebuild`. Requirement 12.2.

## Result

**Not reproduced.** In headless Chromium 148, creating a session from `/new-session`
returned `201 Created` and navigated to `/session/<id>` in every condition below. No
request of the flow (creation, then `GET` session, messages, agent, model, provider,
permission requests) returned a 4xx status.

## How it was run

- Script: `tools/parity/browser/repro-session-create.spec.ts` with
  `repro-session-create.config.ts`. It opens `/new-session`, types into the "Session
  title" input (the screen has no prompt field), clicks "Create session", and logs for every
  `/api` call the URL, request headers (including `Origin`), request body, response
  status and response body. Env: `BELLU_REPRO_URL`, `BELLU_REPRO_TITLE`, `BELLU_REPRO_PASSWORD`.
- Server: `bellu serve` built with `-tags embedweb` (stripped, `-ldflags="-s -w"`, written
  to `/tmp` because the default linker output failed with "disk quota exceeded"), with an
  isolated `HOME=/tmp/repro-home`.
- Ports 4097 and 3000 were already used by servers that were not started by this task, so
  the run used 4197 (`bellu serve`) and 3100 (Vite, `BELLU_DEV_PROXY=http://127.0.0.1:4197`).
- `make release` could not run as written: `pnpm install --frozen-lockfile` fails because
  `web/pnpm-lock.yaml` is out of date with `packages/ui/package.json` (dependencies added by
  task 1.1 and not yet locked). The embedded build was produced with the same steps minus the
  install: `pnpm --filter @bellucode/app run build`, copy `dist` to `internal/webui/dist`,
  `go build -tags embedweb`.

## Conditions tried

| Target | Password | Title typed | Origin sent | Result |
|---|---|---|---|---|
| Vite dev `http://localhost:3100` (proxy, `changeOrigin`) | none | `repro prompt` | `http://localhost:3100` | 201, navigates |
| Vite dev | none | empty (body `{}`) | same | 201, navigates |
| Vite dev | set, Basic header on every request | `repro prompt` | same | 201, navigates |
| Vite dev | set, no credentials | `repro prompt` | same | 401 `Authentication required`, alert `UnauthorizedRetry` |
| Embedded build `http://127.0.0.1:4197` | none | `repro prompt` | `http://127.0.0.1:4197` | 201, navigates |
| Embedded build | none | empty | same | 201, navigates |
| Embedded build | set, Basic header | `repro prompt` | same | 201, navigates |
| Embedded build | set, no credentials | `repro prompt` | same | 401, alert `UnauthorizedRetry` |

The request in the working case is `POST /api/session`, `content-type: application/json`,
body `{"title":"repro prompt"}` (or `{}` for an empty title), response a session object.

## The four candidates, in order

1. **`Origin` rejected (CORS or origin check returning 400): ruled out.** The browser sends
   `Origin` equal to the page origin. With no password the server does not look at `Origin`
   (a `curl` with `Origin: http://evil.example` also gets 201). With a password, the origin
   check in `internal/auth` (`Origin` host must equal `Host` for cookie auth) answers
   **401**, not 400, and the Vite proxy's `changeOrigin` rewrite would only matter for
   cookie auth.
2. **Body or content type rejected: the server can return 400, but this screen never sends
   such a body.** Server probes (`curl`):
   - empty body, with or without `content-type`: 400 `body: required`
   - `{"title":""}`: 400 `body.title: too_short`
   - title of 257+ characters: 400 `body.title: too_long` (the app blocks more than 256 characters first)
   - `{}`, `{"title":null}`, a valid title, and `content-type: text/plain` with `{}`: 201

   The app sends `{}` for an empty title and `{"title": <trimmed>}` otherwise, with
   `content-type: application/json`, so it cannot produce these 400s today.
3. **Wrong path (double `/api`): ruled out.** The embedded build calls `/api/session`
   (a manual `POST /api/api/session` returns 404, not 400).
4. **Error from a later call attributed to session creation: ruled out for the current
   build.** All follow-up calls returned 200.

## Most likely explanation

The client turns any 400 into the message `Bad Request` (it uses `res.statusText`,
`web/packages/client/src/runtime/request.ts`), and the server's JSON message is dropped. A
400 from the validation cases in candidate 2 would show only "Bad Request". The one
observed failure was probably such a validation 400 from an earlier build of the app or a
non-browser client. It cannot be confirmed from the current code.

## Consequences for the next tasks

- Task 3.2: because the failure did not reproduce, add the Playwright check that session
  creation returns 201 and navigates (the spec in this task can be reused as that check),
  and ask the user for the exact steps they used (URL, password set or not, title typed,
  browser).
- Task 3.3 (show the server message) addresses the lost detail directly.

## Side effects

An earlier attempt of this task ran against servers already listening on ports 3000 and
4097 (not started by this task) and created one session titled "repro prompt" in that
server's data. It can be deleted from the session list.
