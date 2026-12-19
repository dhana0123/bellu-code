import { useSearchParams } from "@solidjs/router";
import { createEffect, createMemo, on, onCleanup, Show } from "solid-js";
import { ListDock, RequestError } from "@bellucode/ui";
import { FindingsDock } from "./dock";
import { FindingsList } from "./list";
import {
  createFindingsStore,
  ecosystemCounts,
  EMPTY_FILTERS,
  filterRows,
  filtersFromQuery,
  filtersToQuery,
  hasActiveFilters,
  httpFetcher,
  listedRows,
  projectsOf,
  severityCounts,
  type Filters,
  type PageFetcher,
  type Severity,
} from "./store";
import { Summary } from "./summary";
import { Toolbar } from "./toolbar";

/** Findings screen. Filters live in the URL query so a reload or shared link restores them. */
export function FindingsPage(props: { fetcher?: PageFetcher }) {
  const [params, setParams] = useSearchParams();
  const store = createFindingsStore(props.fetcher ?? httpFetcher());
  onCleanup(store.dispose);

  const filters = createMemo(() => filtersFromQuery(params as Record<string, string | string[] | undefined>));
  const update = (patch: Partial<Filters>) => setParams(filtersToQuery({ ...filters(), ...patch }));

  // Search, purl and ecosystem filter loaded rows, so only the server-side filters start a new load.
  createEffect(
    on(
      () => `${filters().severity}|${filters().status}|${filters().asset}`,
      () => void store.load(filters()),
    ),
  );

  const filtered = createMemo(() => filterRows(store.rows(), filters()));
  const counts = createMemo(() => severityCounts(filtered()));
  const listed = createMemo(() => listedRows(filtered(), filters().severity));
  const hiddenInfo = () => filtered().length - listed().length;

  return (
    <section data-screen="Findings" data-component="findings" class="flex flex-col gap-4">
      <h1 class="m-0 text-[15px] font-semibold">Findings</h1>
      <Summary
        severity={filters().severity}
        counts={counts()}
        more={store.hasMore()}
        onSeverity={(severity: Severity) => update({ severity: filters().severity === severity ? "all" : severity })}
      />
      <Toolbar
        filters={filters()}
        projects={projectsOf(store.rows())}
        ecosystems={ecosystemCounts(store.rows())}
        loading={store.loading()}
        clearable={hasActiveFilters(filters())}
        onChange={update}
        onClear={() => update(EMPTY_FILTERS)}
        onRefresh={() => void store.load(filters())}
      />
      <Show when={store.failure()}>
        {(reason) => (
          <RequestError
            error={reason() === "unavailable" ? "Findings are not available on this server." : store.message() || "Could not load findings."}
            onRetry={() => void (store.rows().length > 0 ? store.more(filters()) : store.load(filters()))}
          />
        )}
      </Show>
      <ListDock
        aria-label="Finding details"
        list={(ctx) => (
          <FindingsList
            rows={listed()}
            hiddenInfo={hiddenInfo()}
            loading={store.loading()}
            firstRun={store.rows().length === 0 && !hasActiveFilters(filters())}
            hasMore={store.hasMore()}
            truncated={store.truncated()}
            selected={ctx.selected}
            onOpen={(finding) => ctx.select(finding.id)}
            onMore={() => void store.more(filters())}
          />
        )}
        dock={(id) => <FindingsDock finding={store.rows().find((f) => f.id === id)} />}
      />
    </section>
  );
}
