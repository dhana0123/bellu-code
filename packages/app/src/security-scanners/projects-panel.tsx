import { createEffect, createMemo, createSignal, For, onCleanup, Show, untrack } from "solid-js"
import { useLanguage } from "@/runtime/i18n/language"
import { useServerSDK } from "@/runtime/server/client"
import { failureReason, rejection } from "@/security-findings/query"
import { formatTime } from "@/security-findings/time"
import { POLL_INTERVAL_MS, REQUEST_TIMEOUT_MS } from "./model"
import {
  canRemove,
  canScan,
  choiceValid,
  defaultChoice,
  isPartial,
  SCAN_MODES,
  scanBody,
  type ScanChoice,
  type ScanMode,
  idle,
  initial,
  isBusy,
  lastRun,
  selectActing,
  selectAvailable,
  selectBusy,
  selectFailure,
  selectFirstLoad,
  selectItems,
  selectMessage,
  selectPolling,
  severityCounts,
  transition,
  transitionAction,
  type RootAction,
  type RootActionEvent,
  type RootsEvent,
} from "./projects-machine"

/**
 * Projects. The roots come from `scans.projects()`: the latest bellu-scan project scan of each Scan_Root with its
 * status, last run, versions, per-engine status, data source, unresolved purls, severity counts and warnings. The list
 * reloads every 5 s while a scan is queued or running. "Scan now" starts a forced scan, and a root can be added or
 * removed (stored findings stay).
 */
export function ProjectScansPanel() {
  const language = useLanguage()
  const sdk = useServerSDK()
  const [machine, setMachine] = createSignal(initial)
  const [actions, setActions] = createSignal(idle)
  const [path, setPath] = createSignal("")
  const [choice, setChoice] = createSignal<ScanChoice>(defaultChoice)

  const dispatch = (event: RootsEvent) => {
    const previous = untrack(machine)
    const next = transition(previous, event)
    if (next !== previous) setMachine(next)
  }
  const dispatchAction = (event: RootActionEvent) => {
    const previous = untrack(actions)
    const next = transitionAction(previous, event)
    if (next !== previous) setActions(next)
  }
  onCleanup(() => {
    dispatch({ type: "disposed" })
    dispatchAction({ type: "disposed" })
  })

  // Driver: each load attempt starts one request, and a stale or disposed attempt aborts it.
  const load = createMemo(() => {
    const current = machine()
    return current.type === "loading" ? current.attempt : undefined
  })
  createEffect(() => {
    const attempt = load()
    if (attempt === undefined) return
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS)
    onCleanup(() => {
      clearTimeout(timer)
      controller.abort()
    })
    void sdk.api.experimental.scans.projects({ signal: controller.signal }).then(
      (page) => dispatch({ type: "loaded", attempt, items: page.items, available: page.available }),
      (error: unknown) => dispatch({ type: "failed", attempt, reason: failureReason(error) }),
    )
  })

  // Driver: while a scan is queued or running, a ready list reloads every 5 s.
  const polling = createMemo(() => selectPolling(machine()))
  createEffect(() => {
    if (!polling()) return
    const timer = setTimeout(() => dispatch({ type: "refresh" }), POLL_INTERVAL_MS)
    onCleanup(() => clearTimeout(timer))
  })

  // Driver: one action request at a time. A rejection comes back as an inline message.
  const running = createMemo(
    () => {
      const current = actions()
      return current.type === "busy" ? current : undefined
    },
    undefined,
    { equals: (a, b) => a?.attempt === b?.attempt },
  )
  createEffect(() => {
    const current = running()
    if (!current) return
    const action = current.action
    const api = sdk.api.experimental.scans
    const call = () => {
      if (action.name === "scan") return api.project(scanBody(action.path, action.choice ?? defaultChoice))
      if (action.name === "add") return api.addRoot({ path: action.path })
      return api.removeRoot({ path: action.path })
    }
    void call().then(
      () => {
        dispatchAction({ type: "succeeded", attempt: current.attempt })
        if (action.name === "add") setPath("")
        dispatch({ type: "refresh" })
      },
      (error: unknown) =>
        dispatchAction({
          type: "rejected",
          attempt: current.attempt,
          message: rejection(error).message || language.t("security.scanners.error.action"),
        }),
    )
  })
  const submit = (action: RootAction) => dispatchAction({ type: "submit", action })
  const trimmed = () => path().trim()
  const available = () => selectAvailable(machine())

  return (
    <section data-slot="section" data-part="projects" aria-labelledby="ss-projects">
      <div data-slot="section-header">
        <h2 id="ss-projects">{language.t("security.scanners.projects.title")}</h2>
        <span data-slot="availability" data-available={available()}>
          {available()
            ? language.t("security.scanners.projects.available")
            : language.t("security.scanners.projects.unavailable")}
        </span>
      </div>
      <Show when={selectFailure(machine())}>
        {(reason) => (
          <div data-slot="load-error" role="alert">
            <p>
              {reason() === "unavailable"
                ? language.t("security.scanners.error.unavailable")
                : language.t("security.scanners.projects.error.failed")}
            </p>
            <button type="button" class="ss-button" onClick={() => dispatch({ type: "refresh" })}>
              {language.t("security.scanners.retry")}
            </button>
          </div>
        )}
      </Show>
      <form
        data-slot="form"
        onSubmit={(event) => {
          event.preventDefault()
          if (trimmed() === "") return
          submit({ name: "add", path: trimmed() })
        }}
      >
        <label>
          <span>{language.t("security.scanners.projects.path")}</span>
          <input value={path()} onInput={(event) => setPath(event.currentTarget.value)} />
        </label>
        <button type="submit" class="ss-button" data-variant="primary" disabled={selectBusy(actions()) || trimmed() === ""}>
          {language.t("security.scanners.projects.add")}
        </button>
      </form>
      <fieldset data-slot="scan-options">
        <legend>{language.t("security.scanners.projects.options")}</legend>
        <label>
          <span>{language.t("security.scanners.projects.mode")}</span>
          <select
            value={choice().mode}
            onChange={(event) => setChoice({ ...choice(), mode: event.currentTarget.value as ScanMode })}
          >
            <For each={SCAN_MODES}>
              {(mode) => <option value={mode}>{language.t(`security.scanners.projects.mode.${mode}`)}</option>}
            </For>
          </select>
        </label>
        <Show when={choice().mode === "diff"}>
          <label>
            <span>{language.t("security.scanners.projects.ref")}</span>
            <input value={choice().ref} onInput={(event) => setChoice({ ...choice(), ref: event.currentTarget.value })} />
          </label>
        </Show>
        <label>
          <span>{language.t("security.scanners.projects.baseline")}</span>
          <input
            value={choice().baseline}
            onInput={(event) => setChoice({ ...choice(), baseline: event.currentTarget.value })}
          />
        </label>
        <Show when={choice().mode === "diff" || choice().mode === "staged" || choice().baseline.trim() !== ""}>
          <p data-slot="hint">{language.t("security.scanners.projects.partialHint")}</p>
        </Show>
      </fieldset>
      <Show when={selectMessage(actions())}>
        {(message) => (
          <p data-slot="inline-error" role="alert">
            {message()}
          </p>
        )}
      </Show>
      <Show
        when={selectItems(machine()).length > 0}
        fallback={
          <p data-slot="hint">
            {selectFirstLoad(machine())
              ? language.t("security.scanners.loading")
              : language.t("security.scanners.projects.empty")}
          </p>
        }
      >
        <ul data-slot="roots">
          <For each={selectItems(machine())}>
            {(root) => (
              <li data-slot="root" data-status={root.status}>
                <div data-slot="root-head">
                  <code data-slot="root-path">{root.path}</code>
                  <span data-status={root.status}>
                    {available() || root.status !== "never"
                      ? language.t(`security.scanners.root.${root.status}`)
                      : language.t("security.scanners.root.unavailable")}
                  </span>
                  <Show when={isBusy(root)}>
                    <span data-slot="progress" role="progressbar" aria-label={language.t("security.scanners.projects.progress")} />
                  </Show>
                  <span data-slot="root-actions">
                    <button
                      type="button"
                      class="ss-button"
                      data-variant="primary"
                      disabled={!canScan(root, available()) || selectBusy(actions()) || !choiceValid(choice())}
                      aria-busy={selectActing(actions(), "scan", root.path)}
                      onClick={() => submit({ name: "scan", path: root.path, choice: choice() })}
                    >
                      {language.t("security.scanners.projects.scan")}
                    </button>
                    <Show when={canRemove(root)}>
                      <button
                        type="button"
                        class="ss-button"
                        disabled={selectBusy(actions())}
                        aria-busy={selectActing(actions(), "remove", root.path)}
                        onClick={() => submit({ name: "remove", path: root.path })}
                      >
                        {language.t("security.scanners.projects.remove")}
                      </button>
                    </Show>
                  </span>
                </div>
                <dl data-slot="facts">
                  <dt>{language.t("security.scanners.projects.lastRun")}</dt>
                  <dd>{lastRun(root) ? formatTime(lastRun(root)!) : language.t("security.scanners.never")}</dd>
                  <Show when={root.mode}>
                    {(value) => (
                      <>
                        <dt>{language.t("security.scanners.projects.mode")}</dt>
                        <dd>
                          {language.t(`security.scanners.projects.mode.${value()}`)}
                          <Show when={isPartial(root)}> ({language.t("security.scanners.projects.partial")})</Show>
                        </dd>
                      </>
                    )}
                  </Show>
                  <Show when={root.toolVersion}>
                    {(value) => (
                      <>
                        <dt>{language.t("security.scanners.projects.toolVersion")}</dt>
                        <dd>{value()}</dd>
                      </>
                    )}
                  </Show>
                  <Show when={root.rulePackVersion}>
                    {(value) => (
                      <>
                        <dt>{language.t("security.scanners.projects.rulePack")}</dt>
                        <dd>{value()}</dd>
                      </>
                    )}
                  </Show>
                  <Show when={root.dataSource}>
                    {(value) => (
                      <>
                        <dt>{language.t("security.scanners.projects.dataSource")}</dt>
                        <dd>{value()}</dd>
                        <dt>{language.t("security.scanners.projects.unresolved")}</dt>
                        <dd>{root.unresolvedPurls ?? 0}</dd>
                      </>
                    )}
                  </Show>
                  <Show when={severityCounts(root).length > 0}>
                    <dt>{language.t("security.scanners.projects.severity")}</dt>
                    <dd data-slot="severity">
                      <For each={severityCounts(root)}>
                        {(item) => (
                          <span data-severity={item.severity}>
                            {item.severity} {item.count}
                          </span>
                        )}
                      </For>
                    </dd>
                  </Show>
                </dl>
                <Show when={root.status === "failed" && root.error}>
                  {(message) => (
                    <p data-slot="inline-error" role="alert">
                      {message()}
                    </p>
                  )}
                </Show>
                <Show when={root.engines.length > 0}>
                  <ul data-slot="engines" aria-label={language.t("security.scanners.projects.engines")}>
                    <For each={root.engines}>
                      {(engine) => (
                        <li data-engine-status={engine.status}>
                          <strong>{engine.name}</strong> {language.t(`security.scanners.engine.${engine.status}`)}
                          <Show when={engine.reason}>{(reason) => <span data-slot="reason"> {reason()}</span>}</Show>
                        </li>
                      )}
                    </For>
                  </ul>
                </Show>
                <Show when={root.warnings.length > 0}>
                  <ul data-slot="warnings" aria-label={language.t("security.scanners.projects.warnings")}>
                    <For each={root.warnings}>{(warning) => <li>{warning}</li>}</For>
                  </ul>
                </Show>
              </li>
            )}
          </For>
        </ul>
      </Show>
    </section>
  )
}
