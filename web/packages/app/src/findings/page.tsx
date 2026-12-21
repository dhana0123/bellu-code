import { useNavigate, useSearchParams } from "@solidjs/router";
import { createRequester, createScansApi, type FindingDetail, type FindingsApi, type ScansApi } from "@bellucode/client";
import { createEffect, createMemo, createSignal, on, onCleanup, onMount, Show } from "solid-js";
import { ListDock, RequestError, toast, useSelectedItem } from "@bellucode/ui";
import { HeaderContent, useHeaderSlot } from "../shell/header-slot";
import { useEvents, type EventListener } from "../events/provider";
import { useDock } from "../shell/right-dock";
import { useShellData } from "../shell/shell-data";
import { FilterChips } from "./chips";
import { FindingsDock } from "./dock";
import { FileTab } from "./file-tab";
import { useFixEnv } from "./fix-env";
import { launchFix } from "./fix-launcher";
import { defaultFindingsApi, findingLocation } from "./location";
import { buildStatusRequest } from "./status-request";
import { FindingsList } from "./list";
import { readGroupBy, writeGroupBy, type GroupBy } from "./groups";
import { listedRows } from "./listed";
import { projectOptions, resolveSelection, type SwitcherProject, type SwitcherRoot } from "./project-options";
import {
  createFindingsStore,
  ecosystemCounts,
  EMPTY_FILTERS,
  filterRows,
  filtersFromQuery,
  filtersToQuery,
  hasActiveFilters,
  httpFetcher,
  listKey,
  type Filters,
  type Finding,
  type PageFetcher,
} from "./store";
import { Toolbar } from "./toolbar";
import { BasicBanner, BasicSummary } from "../scanners/basic-banner";
import { createVulnSource, defaultVulnSourceApi, type VulnSourceApi } from "../scanners/source";

const STATUS_DONE = { ignored: "Finding ignored.", resolved: "Finding closed.", open: "Finding reopened." } as const;

/** Dock tab keys of the finding details and of its file. */
const FINDING_PANEL = "finding";
const FILE_PANEL = "finding-file";

/** The app's event listener when the page runs under the events provider; none otherwise. */
function eventsListen(): ((listener: EventListener) => () => void) | undefined {
  try {
    return useEvents().listen;
  } catch {
    return undefined;
  }
}
/** The shell's projects when the page runs inside the shell; none otherwise. */
function shellProjects(): () => readonly SwitcherProject[] {
  try {
    return useShellData().projects;
  } catch {
    return () => [];
  }
}

/**
 * Findings screen. Filters and the selected finding live in the URL query, so a reload or shared link restores
 * them. `projects` and `scans` feed the project switcher; both default to the shell's.
 */
export function FindingsPage(props: {
  fetcher?: PageFetcher;
  api?: FindingsApi;
  projects?: () => readonly SwitcherProject[];
  scans?: Pick<ScansApi, "roots">;
  /** Source of the active vulnerability database kind; the server's by default. */
  vulnApi?: VulnSourceApi;
  /** Registers a listener for server events; the app's event stream by default. */
  listen?: (listener: EventListener) => () => void;
}) {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const store = createFindingsStore(props.fetcher ?? httpFetcher());
  onCleanup(store.dispose);
  const projects = props.projects ?? shellProjects();
  const vuln = createVulnSource(props.vulnApi ?? defaultVulnSourceApi());

  const filters = createMemo(() => filtersFromQuery(params as Record<string, string | string[] | undefined>));
  // A filter change replaces the history entry, so Back leaves the page instead of stepping through filters.
  const update = (patch: Partial<Filters>) => setParams(filtersToQuery({ ...filters(), ...patch }), { replace: true });

  // Scan roots give each project its `assetId`. A failed load leaves the switcher with the raw asset ids only.
  const [roots, setRoots] = createSignal<readonly SwitcherRoot[]>([]);
  onMount(() => {
    if (projects().length === 0 && !props.scans) return;
    const scans = props.scans ?? createScansApi(createRequester({ baseUrl: "" }));
    scans
      .roots()
      .then((page) => setRoots(page.items))
      .catch(() => undefined);
  });
  const options = createMemo(() => projectOptions(projects(), roots()));
  const assetLabel = () => resolveSelection(filters().asset, options()).label;

  // Search, purl, ecosystem and file filter loaded rows, so only the server-side filters and sort start a new load.
  createEffect(
    on(
      () => listKey(filters()),
      () => void store.load(filters()),
    ),
  );

  // A saved status updates the list row under the filters in force now, whichever finding is open.
  const onSaved = (updated: FindingDetail) => store.update(updated as unknown as Finding, filters());

  // A status change or rescan result (by the agent, a user or a scan) refreshes the rows and the open details.
  const [reloadKey, setReloadKey] = createSignal(0);
  const listen = props.listen ?? eventsListen();
  onMount(() => {
    if (!listen) return;
    onCleanup(
      listen((event) => {
        if (event.type !== "finding.updated") return;
        const asset = filters().asset;
        if (asset && event.data.asset_id && event.data.asset_id !== asset) return;
        void store.refresh(filters());
        const open = selection.selected();
        if (open && (event.data.ids ?? []).includes(open)) setReloadKey((n) => n + 1);
      }),
    );
  });
  const [groupBy, setGroupBy] = createSignal<GroupBy>(readGroupBy());
  const changeGroupBy = (value: GroupBy) => {
    setGroupBy(value);
    writeGroupBy(value);
  };

  // Inside the shell the details open in its right dock, the same dock sessions use. The selected id stays in the
  // `item` query, so a reload or shared link reopens it; closing the dock or showing another tool clears it.
  const dock = useDock();
  const selection = useSelectedItem();
  const findingTitle = () => store.rows().find((f) => f.id === selection.selected())?.title ?? "Finding";
  // The finding counts as shown while its tab is open, even when the file tab is the one in front.
  const showsFinding = () => dock?.open() === true && dock.panels().some((p) => p.key === FINDING_PANEL);
  /** Opens the finding's whole file in a second dock tab, with its lines marked. */
  const openFile = (finding: Finding) => {
    const loc = findingLocation(finding);
    if (!dock || !loc) return;
    const name = loc.ref.split(/[\\/]/).filter(Boolean).at(-1) ?? loc.ref;
    dock.openPanel({
      key: FILE_PANEL,
      title: () => (loc.line ? `${name}:${loc.line}` : name),
      render: () => <FileTab id={finding.id} finding={finding} api={props.api} />,
    });
  };
  if (dock) {
    createEffect(
      on(selection.selected, (id, prev) => {
        if (!id) return;
        // A new finding: its file tab replaces the previous finding's one only when opened again.
        if (prev && prev !== id) dock.closePanel(FILE_PANEL);
        if (showsFinding()) {
          dock.selectPanel(FINDING_PANEL);
          return;
        }
        dock.openPanel({
          key: FINDING_PANEL,
          title: findingTitle,
          render: () => (
            <Show when={selection.selected()} keyed>
              {(current) => (
                <FindingsDock
                  id={current}
                  finding={store.rows().find((f) => f.id === current)}
                  api={props.api}
                  onSaved={onSaved}
                  openFile={openFile}
                  reloadKey={reloadKey()}
                />
              )}
            </Show>
          ),
        });
      }),
    );
    createEffect(
      on(
        showsFinding,
        (shown) => {
          const id = selection.selected();
          if (shown || !id) return;
          selection.close();
          [...document.querySelectorAll<HTMLElement>("[data-finding]")].find((el) => el.dataset.finding === id)?.focus();
        },
        { defer: true },
      ),
    );
  }

  // Row menu actions: Fix starts a Bellu Code session, Ignore and Close change the status from the list.
  const fixEnv = useFixEnv();
  let findingsApi: FindingsApi | undefined;
  const fixFinding = (finding: Finding) => void launchFix(fixEnv, finding);
  const setFindingStatus = async (finding: Finding, status: "ignored" | "resolved" | "open") => {
    try {
      const updated = await (props.api ?? (findingsApi ??= defaultFindingsApi())).setStatus(finding.id, buildStatusRequest(status));
      onSaved(updated);
      toast.success(STATUS_DONE[status]);
    } catch (error) {
      toast.error(error instanceof Error && error.message ? error.message : "Could not change the status.");
    }
  };

  const filtered = createMemo(() => filterRows(store.rows(), filters()));
  const listed = createMemo(() => listedRows(filtered(), filters().severity));
  const hiddenInfo = () => filtered().length - listed().length;

  return (
    <section data-screen="Findings" data-component="findings" class="flex h-full min-h-0 flex-col text-[13px]">
      {/* Inside the shell the title sits in its top bar, so the page starts with the toolbar. */}
      <Show
        when={useHeaderSlot()}
        fallback={
          <header class="flex h-11 shrink-0 items-center border-b border-hairline px-4">
            <h1 class="m-0 text-[13px] font-semibold text-foreground">Findings</h1>
          </header>
        }
      >
        <HeaderContent>
          <h1 class="m-0 px-1 text-[13px] font-semibold text-foreground">Findings</h1>
        </HeaderContent>
      </Show>
      <Show when={vuln.bannerVisible() || vuln.summaryVisible()}>
        <div class="flex shrink-0 flex-col gap-2 border-b border-hairline px-3 py-2">
          <BasicBanner kind={vuln.kind()} dismissed={vuln.dismissed()} onDismiss={vuln.dismiss} onSignIn={() => navigate("/security/scanners")} />
          <BasicSummary kind={vuln.kind()} />
        </div>
      </Show>
      <Toolbar
        filters={filters()}
        options={options()}
        ecosystems={ecosystemCounts(store.rows())}
        total={listed().length}
        overview={filtered()}
        groupBy={groupBy()}
        loading={store.loading()}
        onChange={update}
        onGroupBy={changeGroupBy}
        onRefresh={() => void store.load(filters())}
      />
      <Show when={hasActiveFilters(filters()) || store.failure()}>
        <div class="flex shrink-0 flex-col gap-2 border-b border-hairline px-3 py-2">
          <FilterChips
            filters={filters()}
            assetLabel={assetLabel()}
            onRemove={(key) => update({ [key]: EMPTY_FILTERS[key] })}
            onClear={() => update(EMPTY_FILTERS)}
          />
          <Show when={store.failure()}>
            {(reason) => (
              <RequestError
                error={reason() === "unavailable" ? "Findings are not available on this server." : store.message() || "Could not load findings."}
                onRetry={
                  reason() === "unavailable"
                    ? undefined
                    : () => void (store.rows().length > 0 ? store.more(filters()) : store.load(filters()))
                }
              />
            )}
          </Show>
        </div>
      </Show>
      <div class="min-h-0 flex-1">
        <Show
          when={!dock}
          fallback={
            <div class="h-full overflow-auto">
              <FindingsList
                rows={listed()}
                groupBy={groupBy()}
                hiddenInfo={hiddenInfo()}
                loading={store.loading()}
                firstRun={store.rows().length === 0 && !hasActiveFilters(filters())}
                hasMore={store.hasMore()}
                truncated={store.truncated()}
                selected={showsFinding() ? selection.selected() : undefined}
                onOpen={(finding) => selection.select(finding.id)}
                onMore={() => void store.more(filters())}
                onFix={fixFinding}
                onStatus={(finding, status) => void setFindingStatus(finding, status)}
              />
            </div>
          }
        >
          <ListDock
            aria-label="Finding details"
            list={(ctx) => (
              <FindingsList
                rows={listed()}
                groupBy={groupBy()}
                hiddenInfo={hiddenInfo()}
                loading={store.loading()}
                firstRun={store.rows().length === 0 && !hasActiveFilters(filters())}
                hasMore={store.hasMore()}
                truncated={store.truncated()}
                selected={ctx.selected}
                onOpen={(finding) => ctx.select(finding.id)}
                onMore={() => void store.more(filters())}
                onFix={fixFinding}
                onStatus={(finding, status) => void setFindingStatus(finding, status)}
              />
            )}
            dock={(id) => (
              <FindingsDock id={id} finding={store.rows().find((f) => f.id === id)} api={props.api} onSaved={onSaved} reloadKey={reloadKey()} />
            )}
          />
        </Show>
      </div>
    </section>
  );
}
