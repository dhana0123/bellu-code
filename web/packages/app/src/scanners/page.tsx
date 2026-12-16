import { createRequester, createScansApi } from "@bellucode/client";
import { For, Show, onCleanup, onMount } from "solid-js";
import { useEvents, type EventListener } from "../events/provider";
import { ScreenError, describeError } from "../shell/errors";
import { createCveState, describeCve } from "./cve";
import { EngineList } from "./engines";
import { createScannersStore, formatDuration, totalMs, type ScannersApi } from "./store";

const busy = (root: { status: string }) => root.status === "queued" || root.status === "running";
const defaultApi = () => createScansApi(createRequester({ baseUrl: "" }));

/**
 * Scanners screen: project switcher, the engine list with status indicators and enable toggles, and the scanners the
 * server offers. Scan start and live progress arrive with the projects module.
 */
export function ScannersPage(props: { api?: ScannersApi; listen?: (listener: EventListener) => () => void }) {
  const api = props.api ?? defaultApi();
  const store = createScannersStore(api);
  const cve = createCveState(api);
  const listen = props.listen ?? useEvents().listen;
  onMount(() => {
    onCleanup(listen((event) => store.applyEvent(event)));
    void store.load();
    void cve.load();
  });

  return (
    <div data-component="security-scanners">
      <header data-slot="topbar">
        <Show when={store.roots().length > 0}>
          <select
            data-slot="project-switcher"
            aria-label="Project"
            value={store.project()?.path}
            onChange={(event) => store.pick(event.currentTarget.value)}
          >
            <For each={store.roots()}>{(root) => <option value={root.path}>{root.path}</option>}</For>
          </select>
          <span data-slot="crumb-sep" aria-hidden="true">
            /
          </span>
        </Show>
        <span data-slot="crumb-page">Scanners</span>
      </header>
      <ScreenError error={store.error()} onRetry={() => void store.load()}>
        <Show when={store.loading() && store.scanners().length === 0 && store.roots().length === 0}>
          <p role="status">Loading scanners</p>
        </Show>
        <Show when={store.project()}>
          {(root) => (
            <>
              <p data-slot="engine-total">
                {store.selected().length} selected · ~{formatDuration(totalMs(store.selected(), root()))}
              </p>
              <div data-slot="scan-actions">
                <button
                  type="button"
                  data-slot="scan-start"
                  disabled={store.starting() || busy(root()) || store.selected().length === 0}
                  onClick={() => void store.start()}
                >
                  {busy(root()) ? "Scanning" : "Start scan"}
                </button>
                <Show when={busy(root())}>
                  <span data-slot="scan-progress" role="status">
                    {store.progress()?.percent === undefined ? "Running" : `${store.progress()?.percent}%`}
                  </span>
                </Show>
                <Show when={store.startError()}>
                  <p data-slot="scan-error" role="alert">
                    {describeError(store.startError())}
                  </p>
                </Show>
                <Show when={store.notice()}>
                  <p data-slot="scan-notice" role="status">
                    {store.notice()}
                  </p>
                </Show>
              </div>
              <EngineList
                root={root()}
                engines={store.available()}
                selected={store.selected()}
                progress={store.progress()}
                onToggle={store.toggle}
              />
            </>
          )}
        </Show>
        <Show when={cve.state().type !== "unsupported"}>
          <p data-slot="cve-status" data-state={cve.state().type} role="status">
            {(() => {
              const current = cve.state();
              if (current.type === "loading") return current.data ? describeCve(current.data) : "Loading CVE data";
              if (current.type === "ready") return describeCve(current.data);
              return "CVE data status is unavailable";
            })()}
          </p>
        </Show>
        <Show when={store.scanners().length > 0}>
          <table data-slot="scanner-table" aria-label="Scanners">
            <thead>
              <tr>
                <th>Name</th>
                <th>Kind</th>
                <th>Version</th>
                <th>License</th>
              </tr>
            </thead>
            <tbody>
              <For each={store.scanners()}>
                {(scanner) => (
                  <tr>
                    <td>{scanner.name}</td>
                    <td>{scanner.kind}</td>
                    <td>{scanner.version}</td>
                    <td>{scanner.license}</td>
                  </tr>
                )}
              </For>
            </tbody>
          </table>
        </Show>
      </ScreenError>
    </div>
  );
}
