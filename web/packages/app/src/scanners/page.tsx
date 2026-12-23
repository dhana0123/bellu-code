import { RequestError, createRequester, createScansApi } from "@bellucode/client";
import { ListDock, cn } from "@bellucode/ui";
import { RotateCw } from "lucide-solid";
import { For, Show, createEffect, createSignal, on, onCleanup, onMount, type JSX } from "solid-js";
import { useEvents, type EventListener } from "../events/provider";
import { ScreenError } from "../shell/errors";
import { useDock } from "../shell/right-dock";
import { useShellData } from "../shell/shell-data";
import { describeCve } from "./cve";
import { createIntelState } from "./intel";
import { createVulnSource, defaultVulnSourceApi, type VulnSourceApi } from "./source";
import { ProjectRow } from "./project-row";
import { rowName, rowPath, type ScanItemProps } from "./scan-item";
import { lastWorkedPath, type Row } from "./rows";
import { ScanDock, type ScanDockTab } from "./scan-dock";
import { createScannersStore, type BelluScanStatus, type ScannersApi } from "./store";

const defaultApi = () => createScansApi(createRequester({ baseUrl: "" }));
const GROUP = "border-b border-hairline bg-layer-2 px-3 py-1.5 text-[12px] font-medium text-muted-foreground";
const LIST = "flex flex-col";
/** Same centered column as the Projects page. */
const COLUMN = "mx-auto flex w-full max-w-3xl flex-col gap-3 px-6 pt-3 pb-8";
const CARD = "flex flex-col overflow-hidden rounded-lg border border-hairline bg-layer-1";
const ICON_BUTTON =
  "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";
/** Dock tab key of one project's scan details. */
const scanPanel = (path: string) => `scan:${path}`;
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
 * data status. Clicking a row expands its engine picker; its Details button opens the scan details in the right dock,
 * and Scan starts a scan and opens the dock on its log.
 */
export function ScannersPage(props: { api?: ScannersApi; vulnApi?: VulnSourceApi; listen?: (listener: EventListener) => () => void }) {
  const api = props.api ?? defaultApi();
  const shell = useShellData();
  const store = createScannersStore(api, undefined, { projects: shell.projects });
  const listen = props.listen ?? useEvents().listen;
  const intel = createIntelState(api);
  const vuln = createVulnSource(props.vulnApi ?? defaultVulnSourceApi());
  const reload = () => {
    void store.load();
    void store.loadCve();
  };
  onMount(() => {
    onCleanup(listen((event) => store.applyEvent(event)));
    onCleanup(() => intel.dispose());
    reload();
    void intel.load();
  });
  // A new Intel connection changes the key and mode behind the CVE data, so fetch the status again.
  const connected = () => intel.state().type === "connected";
  createEffect(
    on(connected, (now, before) => {
      if (now && before === false) void store.loadCve();
    }),
  );

  // The project worked on most recently starts expanded. A row the user opens or closes keeps that choice, also
  // when the list refreshes and rebuilds its rows.
  const [chosen, setChosen] = createSignal<Readonly<Record<string, boolean>>>({});
  const isOpen = (path: string) => chosen()[path] ?? path === lastWorkedPath(store.rows());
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
    // An uninstalled CVE database is not shown at all.
    if (data && !data.dbInstalled) return undefined;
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
    get loadingLog() {
      return store.isLoadingLog(rowPath(row));
    },
    onOpenLog: (path) => void store.loadLog(path),
    get run() {
      return store.streamRuns()[rowPath(row)];
    },
    onScan: (path) => void store.startRow(path),
    onToggleEngine: store.toggleFor,
    onAutoScan: (path, value) => void store.setAutoScan(path, value),
  });
  const rowFor = (path: string) => store.rows().find((row) => rowPath(row) === path);
  const gone = () => <p class="p-4 text-[13px] text-muted-foreground">This project is no longer in the scan list.</p>;

  // The dock tab of each project: Overview when the row is opened, Log when a scan is started from it.
  const [tabs, setTabs] = createSignal<Readonly<Record<string, ScanDockTab>>>({});
  const tabFor = (path: string): ScanDockTab => tabs()[path] ?? "overview";
  const setTabFor = (path: string, tab: ScanDockTab) => setTabs((all) => ({ ...all, [path]: tab }));
  const dockFor = (row: Row, embedded: boolean) => (
    <ScanDock
      {...itemProps(row)}
      row={row}
      embedded={embedded}
      tab={tabFor(rowPath(row))}
      onTabChange={(tab) => setTabFor(rowPath(row), tab)}
    />
  );

  // Inside the shell the details open as a tab of its right dock, the same dock sessions and findings use. Outside it
  // (no dock provider) the page keeps its own list/dock layout.
  const dock = useDock();
  const panelOpen = (path: string) => dock?.open() === true && dock.tool() === "panel" && dock.panel()?.key === scanPanel(path);
  const openPanel = (path: string) => {
    if (!dock) return;
    dock.openPanel({
      key: scanPanel(path),
      title: () => {
        const current = rowFor(path);
        return current ? `${rowName(current)} scan` : "Scan";
      },
      render: () => <Show when={rowFor(path)} fallback={gone()}>{(current) => dockFor(current(), true)}</Show>,
    });
  };

  // The top bar shows no page title; the heading is for screen readers.
  const header = () => <h1 class="sr-only">Scanners</h1>;

  const content = (ctx: { selected: string | undefined; select: (id: string) => void }): JSX.Element => {
    /** Shows one project in the dock on the given tab. */
    const show = (path: string, tab: ScanDockTab) => {
      setTabFor(path, tab);
      if (dock) openPanel(path);
      else ctx.select(path);
    };
    const list = (rows: Row[]) => (
      <ul class={LIST}>
        <For each={rows}>
          {(row) => (
            <ProjectRow
              {...itemProps(row)}
              row={row}
              open={isOpen(rowPath(row))}
              onOpenChange={(next) => setChosen((all) => ({ ...all, [rowPath(row)]: next }))}
              active={dock ? panelOpen(rowPath(row)) : ctx.selected === rowPath(row)}
              onOpen={(path) => show(path, "overview")}
              onScan={(path) => {
                void store.startRow(path);
                show(path, "log");
              }}
            />
          )}
        </For>
      </ul>
    );
    return (
      // The parent (the shell's main area, or the ListDock list region) owns scrolling.
      // A second scroller here produced two scrollbars.
      <div class="flex flex-col text-[13px]">
        {header()}
        <div>
         <div class={COLUMN}>
        <div data-slot="toolbar" role="toolbar" aria-label="Scanners" class="flex h-7 shrink-0 items-center gap-2">
          <Show when={vuln.kind() === "basic" && vuln.source()}>
            {(source) => (
              <p data-part="source-label" role="status" class="flex min-w-0 flex-1 items-center gap-1.5 text-[12px] text-muted-foreground">
                <span class="truncate">{source().label}</span>
              </p>
            )}
          </Show>
          <Show when={cveLine()} fallback={<Show when={vuln.kind() !== "basic"}><span class="flex-1" /></Show>}>
            {(line) => (
              <p
                data-part="cve"
                data-state={store.cve().type}
                role="status"
                class="flex min-w-0 flex-1 items-center gap-1.5 text-[12px] text-muted-foreground"
              >
                <span
                  aria-hidden="true"
                  class={cn(
                    "size-1.5 shrink-0 rounded-full",
                    store.cve().type === "ready" ? "bg-foreground/70" : "bg-fg-faint",
                  )}
                />
                <span class="truncate">{line()}</span>
              </p>
            )}
          </Show>
          <button type="button" aria-label="Refresh scanners" title="Refresh" class={ICON_BUTTON} onClick={reload}>
            <RotateCw size={14} class={cn(store.loading() && "animate-spin")} />
          </button>
        </div>
          <Show
            when={!isNotFound(store.error())}
            fallback={
              <p role="status" data-state="unavailable" class="px-4 py-4 text-[13px] text-muted-foreground">
                {UNAVAILABLE}
              </p>
            }
          >
            <ScreenError error={store.error()} onRetry={reload}>
             <div class="flex flex-col gap-3">
              <div class="flex flex-col gap-3 empty:hidden">
                <Show when={store.loading() && store.rows().length === 0}>
                  <p role="status" class="text-[13px] text-muted-foreground">
                    Loading scanners
                  </p>
                </Show>
                <Show when={store.belluScan()?.available === false}>
                  <NotFound status={store.belluScan()!} />
                </Show>
              </div>
              <Show when={projectRows().length > 0}>
                <section aria-label="Projects" class={CARD}>
                  <h2 class={GROUP}>Projects</h2>
                  {list(projectRows())}
                </section>
              </Show>
              <Show when={folderRows().length > 0}>
                <section aria-label="Other folders" class={CARD}>
                  <h2 class={GROUP}>Other folders</h2>
                  {list(folderRows())}
                </section>
              </Show>
             </div>
            </ScreenError>
          </Show>
         </div>
        </div>
      </div>
    );
  };

  return (
    <section data-screen="Scanners" aria-label="Scanners" class="h-full min-h-0">
      <Show
        when={dock}
        fallback={
          <ListDock
            aria-label="Scan details"
            list={content}
            dock={(path) => (
              <Show when={rowFor(path)} fallback={<p class="p-4 pr-12 text-[13px] text-muted-foreground">This project is no longer in the scan list.</p>}>
                {(row) => dockFor(row(), false)}
              </Show>
            )}
          />
        }
      >
        {content({ selected: undefined, select: () => {} })}
      </Show>
    </section>
  );
}
