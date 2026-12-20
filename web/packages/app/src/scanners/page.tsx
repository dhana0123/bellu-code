import { RequestError, createRequester, createScansApi } from "@bellucode/client";
import { Alert, AlertDescription, ListDock, cn } from "@bellucode/ui";
import { For, Show, onCleanup, onMount } from "solid-js";
import { useEvents, type EventListener } from "../events/provider";
import { ScreenError } from "../shell/errors";
import { useShellData } from "../shell/shell-data";
import { describeCve } from "./cve";
import { ProjectRow } from "./project-row";
import { rowPath, type ScanItemProps } from "./scan-item";
import type { Row } from "./rows";
import { ScanDock } from "./scan-dock";
import { createScannersStore, type BelluScanStatus, type ScannersApi } from "./store";

const defaultApi = () => createScansApi(createRequester({ baseUrl: "" }));
const HEADING = "px-1 text-[13px] font-semibold text-foreground";
const LIST = "overflow-hidden rounded-lg border border-hairline bg-layer-1";
const UNAVAILABLE = "Scanners are not available on this server.";
const CVE_FAILED = "CVE data status is unavailable";

const isNotFound = (error: unknown) => error instanceof RequestError && error.kind === "not_found";

/** Shown instead of the scanner table when the server found no bellu-scan executable. */
function NotFound(props: { status: BelluScanStatus }) {
  return (
    <section
      aria-label="bellu-scan not found"
      data-state="bellu-scan-missing"
      class="flex flex-col gap-3 rounded-lg border border-hairline bg-layer-1 p-4 text-[13px]"
    >
      <h2 class="font-semibold text-foreground">bellu-scan not found</h2>
      <p class="text-muted-foreground">
        Scans need the bellu-scan executable, and the server could not find it in any of these locations:
      </p>
      <Show when={props.status.searched.length > 0}>
        <ul aria-label="Searched locations" class="flex flex-col gap-1 rounded-md bg-layer-2 p-2">
          <For each={props.status.searched}>
            {(location) => <li class="break-all font-mono text-[12px] text-foreground">{location}</li>}
          </For>
        </ul>
      </Show>
      <p class="text-muted-foreground">
        Put bellu-scan next to the bellu binary, or set <code class="font-mono text-[12px] text-foreground">{props.status.setting}</code>{" "}
        to its path. In a source checkout, run <code class="font-mono text-[12px] text-foreground">make build-dev</code>.
      </p>
    </section>
  );
}

/**
 * Scanners screen: one row per project, an "Other folders" group for scan roots that match no project, and the CVE
 * data status. A row expands to its progress bar and engine list; its Logs button opens the scan log in the right dock.
 */
export function ScannersPage(props: { api?: ScannersApi; listen?: (listener: EventListener) => () => void }) {
  const api = props.api ?? defaultApi();
  const shell = useShellData();
  const store = createScannersStore(api, undefined, { projects: shell.projects });
  const listen = props.listen ?? useEvents().listen;
  const reload = () => {
    void store.load();
    void store.loadCve();
  };
  onMount(() => {
    onCleanup(listen((event) => store.applyEvent(event)));
    reload();
  });

  const projectRows = () => store.rows().filter((row) => row.kind === "project");
  const folderRows = () => store.rows().filter((row) => row.kind === "folder");
  const cveData = () => {
    const current = store.cve();
    return current.type === "unsupported" ? undefined : current.data;
  };
  const cveLine = () => {
    const current = store.cve();
    const data = cveData();
    if (current.type === "unsupported") return undefined;
    if (current.type === "loading") return data ? describeCve(data) : "Loading CVE data";
    if (current.type === "ready") return describeCve(current.data);
    return data ? `${describeCve(data)} · ${CVE_FAILED}` : CVE_FAILED;
  };

  /** Props shared by a card and the dock; getters keep them reactive. */
  const itemProps = (row: Row): ScanItemProps => ({
    row,
    get engines() {
      return store.availableFor(rowPath(row));
    },
    get selected() {
      return store.selectedFor(rowPath(row));
    },
    get starting() {
      return store.isStarting(rowPath(row));
    },
    get unavailable() {
      return store.unavailable();
    },
    get message() {
      return store.rowMessages()[rowPath(row)];
    },
    get run() {
      return store.streamRuns()[rowPath(row)];
    },
    onScan: (path) => void store.startRow(path),
    onToggleEngine: store.toggleFor,
    onAutoScan: (path, value) => void store.setAutoScan(path, value),
  });
  const rowFor = (path: string) => store.rows().find((row) => rowPath(row) === path);
  return (
    <section data-screen="Scanners" aria-label="Scanners" class="h-full min-h-0">
      <ListDock
        aria-label="Scan logs"
        list={(ctx) => {
          const list = (rows: Row[]) => (
            <ul class={LIST}>
              <For each={rows}>
                {(row) => (
                  <ProjectRow
                    {...itemProps(row)}
                    row={row}
                    active={ctx.selected === rowPath(row)}
                    onLogs={(path) => ctx.select(path)}
                  />
                )}
              </For>
            </ul>
          );
          return (
            <div class="mx-auto flex w-full max-w-3xl flex-col gap-4 px-6 py-6">
              <header class="flex h-9 items-center">
                <h1 class="text-[13px] font-semibold text-foreground">Scanners</h1>
              </header>
              <Show
                when={!isNotFound(store.error())}
                fallback={
                  <p role="status" data-state="unavailable" class="text-[13px] text-muted-foreground">
                    {UNAVAILABLE}
                  </p>
                }
              >
                <ScreenError error={store.error()} onRetry={reload}>
                  <Show when={store.loading() && store.rows().length === 0}>
                    <p role="status" class="text-[13px] text-muted-foreground">
                      Loading scanners
                    </p>
                  </Show>
                  <Show when={cveData() && !cveData()!.dbInstalled}>
                    {/* Passive information, not an error: a polite status keeps it out of role=alert. */}
                    <Alert variant="warning" role="status">
                      <AlertDescription>{describeCve(cveData()!)}</AlertDescription>
                    </Alert>
                  </Show>
                  <Show when={cveLine()}>
                    {(line) => (
                      <p
                        data-part="cve"
                        data-state={store.cve().type}
                        role="status"
                        class="flex items-center gap-1.5 px-1 text-[12px] text-muted-foreground"
                      >
                        <span
                          aria-hidden="true"
                          class={cn(
                            "size-1.5 shrink-0 rounded-full",
                            store.cve().type === "ready" ? "bg-success" : store.cve().type === "loading" ? "bg-warning" : "bg-fg-faint",
                          )}
                        />
                        {line()}
                      </p>
                    )}
                  </Show>
                  <Show when={store.belluScan()?.available === false}>
                    <NotFound status={store.belluScan()!} />
                  </Show>
                  <Show when={projectRows().length > 0}>
                    <section aria-label="Projects" class="flex flex-col gap-1.5">
                      {list(projectRows())}
                    </section>
                  </Show>
                  <Show when={folderRows().length > 0}>
                    <section aria-label="Other folders" class="flex flex-col gap-1.5">
                      <h2 class={HEADING}>Other folders</h2>
                      {list(folderRows())}
                    </section>
                  </Show>
                </ScreenError>
              </Show>
            </div>
          );
        }}
        dock={(path) => (
          <Show
            when={rowFor(path)}
            fallback={<p class="p-4 pr-12 text-[13px] text-muted-foreground">This project is no longer in the scan list.</p>}
          >
            {(row) => <ScanDock {...itemProps(row())} row={row()} />}
          </Show>
        )}
      />
    </section>
  );
}
