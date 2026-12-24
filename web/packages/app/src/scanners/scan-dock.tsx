import { TabsContent, TabsList, TabsRoot, TabsTrigger, cn } from "@bellucode/ui";
import { A } from "@solidjs/router";
import { ArrowRight, ScrollText, TriangleAlert } from "lucide-solid";
import { For, Show, createEffect, createSignal, on } from "solid-js";
import { SIGNAL_DOT } from "../findings/list";
import { SeverityBar, type SeverityCounts } from "../findings/overview";
import { ENGINE_NAME } from "./engines";
import { isEngine } from "./engine-logic";
import { engineLines } from "./expanded-row";
import { RowIcon, StatusLine, findingsHref, relativeTime, scanItem, type ScanItem, type ScanItemProps } from "./scan-item";
import { LogView } from "./scan-log";

/** Tabs of the scan dock: the result of the last scan, and the event log. */
export type ScanDockTab = "overview" | "log";

/** Same type scale as the BOM and finding docks: 13px text, 12px muted labels, hairline between sections. */
const SECTION = "flex flex-col gap-2 border-t border-hairline px-4 py-3";
const LABEL = "m-0 text-[12px] font-medium text-muted-foreground";
const MUTED = "m-0 text-[13px] leading-5 text-muted-foreground";
const LINK =
  "inline-flex items-center gap-1 rounded-sm text-[12px] text-muted-foreground transition-colors duration-120 hover:text-foreground " +
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

const SEVERITIES = ["critical", "high", "medium", "low", "info"] as const;
const SEVERITY_LABEL: Record<(typeof SEVERITIES)[number], string> = {
  critical: "Critical",
  high: "High",
  medium: "Medium",
  low: "Low",
  info: "Info",
};
const STATE_LABEL = { waiting: "Waiting", running: "Running", ran: "Ran", skipped: "Skipped", failed: "Failed" } as const;
const STATE_TONE = {
  waiting: "bg-fg-faint",
  running: "bg-foreground animate-pulse",
  ran: "bg-success-foreground",
  skipped: "bg-fg-faint",
  failed: "bg-danger",
} as const;

/** Plain-language text for the warning codes bellu-scan and the server report. */
const WARNING_LABEL: Record<string, string> = {
  egress_not_enforced: "Network access was not blocked during the scan",
  history_files_skipped: "Large files in the git history were skipped",
  parse_error: "Some files could not be parsed",
  taint_cap: "Data-flow tracking reached its limit in some files",
  vuln_unsupported_ecosystem: "Some package ecosystems are not supported",
};

export interface ScanWarning {
  /** Warning code, empty for free text. */
  code: string;
  /** How many times bellu-scan reported it. */
  count?: number;
  /** Extra text after the code, such as the reason. */
  detail?: string;
  /** Readable text for the code, or the warning itself. */
  label: string;
}

/**
 * Reads one stored warning: "bellu-scan warning parse_error (1)" or "egress_not_enforced: reason". Anything else is
 * kept as free text.
 */
export function parseWarning(raw: string): ScanWarning {
  const text = raw.replace(/^bellu-scan warning /, "").trim();
  const match = /^([a-z][a-z0-9_]*)(?: \((\d+)\))?(?::\s*(.+))?$/.exec(text);
  if (!match) return { code: "", label: text };
  const [, code, count, detail] = match;
  return {
    code,
    count: count ? Number(count) : undefined,
    detail: detail || undefined,
    label: WARNING_LABEL[code] ?? code.replace(/_/g, " ").replace(/^./, (c) => c.toUpperCase()),
  };
}

/** "4m 12s" for the time between two ISO stamps; empty when either is missing or unreadable. */
export function scanDuration(start?: string, end?: string): string {
  const ms = Date.parse(end ?? "") - Date.parse(start ?? "");
  if (!Number.isFinite(ms) || ms < 0) return "";
  const sec = Math.round(ms / 1000);
  if (sec < 60) return `${sec}s`;
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min}m ${sec % 60}s`;
  return `${Math.floor(min / 60)}h ${min % 60}m`;
}

function DetailRow(props: { label: string; value: string; title?: string; mono?: boolean }) {
  return (
    <div class="grid grid-cols-[96px_minmax(0,1fr)] items-baseline gap-3 text-[13px] leading-5">
      <dt class="text-[12px] text-muted-foreground">{props.label}</dt>
      <dd class={cn("m-0 break-words text-foreground", props.mono && "font-mono text-[12px]")} title={props.title}>
        {props.value}
      </dd>
    </div>
  );
}

function FindingsSection(props: { item: ScanItem }) {
  const summary = () => props.item.summary();
  const counts = (): SeverityCounts => {
    const out: SeverityCounts = { critical: 0, high: 0, medium: 0, low: 0, info: 0 };
    for (const c of summary().chips) if (c.severity in out) out[c.severity as keyof SeverityCounts] += c.count;
    return out;
  };
  const empty = () => {
    if (props.item.busy()) return "Findings appear here as each stage finishes.";
    if (summary().status === "never") return "Not scanned yet. Run a scan to see findings.";
    if (summary().status === "failed") return "The last scan failed before it reported findings.";
    return "No findings in the last scan.";
  };
  return (
    <section data-region="findings" aria-label="Findings" class={SECTION}>
      <div class="flex items-center justify-between gap-2">
        <h3 class={LABEL}>Findings</h3>
        <Show when={summary().total > 0 && props.item.root()?.assetId}>
          {(id) => (
            <A href={findingsHref(id())} class={LINK}>
              View findings <ArrowRight size={12} />
            </A>
          )}
        </Show>
      </div>
      <Show when={summary().total > 0} fallback={<p class={MUTED}>{empty()}</p>}>
        <p data-part="total" class="m-0 flex items-baseline gap-1.5">
          <span class="text-[20px] leading-6 font-semibold tabular-nums text-foreground">{summary().total}</span>
          <span class="text-[12px] text-muted-foreground">{summary().total === 1 ? "finding" : "findings"}</span>
          <Show when={props.item.busy()}>
            <span data-part="so-far" class="text-[12px] text-muted-foreground">· Found so far</span>
          </Show>
        </p>
        <SeverityBar counts={counts()} total={summary().total} />
        <ul aria-label="By severity" class="m-0 grid list-none grid-cols-5 gap-1 p-0">
          <For each={SEVERITIES}>
            {(severity) => (
              <li
                data-severity={severity}
                class={cn(
                  "flex flex-col gap-0.5 rounded-md border border-hairline px-2 py-1.5",
                  counts()[severity] === 0 && "opacity-50",
                )}
              >
                <span class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                  <span aria-hidden="true" class={cn("size-1.5 shrink-0 rounded-full", SIGNAL_DOT[severity])} />
                  {SEVERITY_LABEL[severity]}
                </span>
                <span class="text-[13px] font-medium tabular-nums text-foreground">{counts()[severity]}</span>
              </li>
            )}
          </For>
        </ul>
      </Show>
    </section>
  );
}

function EnginesSection(props: { item: ScanItem; dock: ScanItemProps }) {
  const lines = () => engineLines(props.item.root(), props.dock.run, props.dock.selected);
  const ran = () => lines().filter((line) => line.state === "ran").length;
  return (
    <section data-region="engines" aria-label="Engines" class={SECTION}>
      <div class="flex items-center justify-between gap-2">
        <h3 class={LABEL}>Engines</h3>
        <Show when={lines().length > 0}>
          <span class="text-[12px] tabular-nums text-muted-foreground">
            {ran()} of {lines().length} ran
          </span>
        </Show>
      </div>
      <Show when={lines().length > 0} fallback={<p class={MUTED}>No engine results yet.</p>}>
        <ul aria-label="Engine results" class="m-0 flex list-none flex-col p-0">
          <For each={lines()}>
            {(line) => (
              <li data-engine={line.name} data-state={line.state} class="flex min-w-0 flex-col gap-0.5 py-1">
                <span class="flex min-w-0 items-center gap-2">
                  <span aria-hidden="true" class={cn("size-1.5 shrink-0 rounded-full", STATE_TONE[line.state])} />
                  <span class="min-w-0 flex-1 truncate text-foreground">{isEngine(line.name) ? ENGINE_NAME[line.name] : line.name}</span>
                  <span class={cn("shrink-0 text-[12px]", line.state === "failed" ? "text-danger" : "text-muted-foreground")}>
                    {STATE_LABEL[line.state]}
                  </span>
                </span>
                <Show when={line.reason}>
                  <span class="break-words pl-3.5 text-[12px] text-muted-foreground">{line.reason}</span>
                </Show>
              </li>
            )}
          </For>
        </ul>
      </Show>
    </section>
  );
}

function WarningsSection(props: { warnings: readonly string[] }) {
  const items = () => props.warnings.map(parseWarning);
  return (
    <Show when={items().length > 0}>
      <section data-region="warnings" aria-label="Warnings" class={SECTION}>
        <h3 class={LABEL}>Warnings ({items().length})</h3>
        <ul aria-label="Warnings" class="m-0 flex list-none flex-col gap-1.5 p-0">
          <For each={items()}>
            {(warning) => (
              <li data-warning={warning.code || undefined} class="flex min-w-0 items-start gap-2">
                <TriangleAlert size={13} aria-hidden="true" class="mt-[3px] shrink-0 text-signal-medium" />
                <span class="flex min-w-0 flex-1 flex-col">
                  <span class="text-foreground">
                    {warning.label}
                    <Show when={warning.count !== undefined && warning.count > 1}>
                      <span class="text-muted-foreground tabular-nums"> · {warning.count}</span>
                    </Show>
                  </span>
                  <Show when={warning.detail}>
                    <span class="break-words text-[12px] text-muted-foreground">{warning.detail}</span>
                  </Show>
                  <Show when={warning.code}>
                    <code class="font-mono text-[11px] text-fg-faint">{warning.code}</code>
                  </Show>
                </span>
              </li>
            )}
          </For>
        </ul>
      </section>
    </Show>
  );
}

function DetailsSection(props: { item: ScanItem }) {
  const root = () => props.item.root();
  const lastAt = () => props.item.summary().lastScanAt;
  const duration = () => (props.item.busy() ? "" : scanDuration(root()?.startedAt, root()?.endedAt));
  const any = () => lastAt() || duration() || root()?.toolVersion || root()?.rulePackVersion || root()?.dataSource;
  return (
    <Show when={any()}>
      <section data-region="details" aria-label="Scan details" class={SECTION}>
        <h3 class={LABEL}>Scan details</h3>
        <dl data-part="meta" class="m-0 flex flex-col gap-1">
          <Show when={lastAt()}>
            {(at) => <DetailRow label="Last scan" value={relativeTime(at())} title={new Date(at()).toLocaleString()} />}
          </Show>
          <Show when={duration()}>{(value) => <DetailRow label="Duration" value={value()} />}</Show>
          <Show when={root()?.toolVersion}>{(value) => <DetailRow label="Tool" value={value()} mono />}</Show>
          <Show when={root()?.rulePackVersion}>{(value) => <DetailRow label="Rule pack" value={value()} mono />}</Show>
          <Show when={root()?.dataSource}>{(value) => <DetailRow label="Data source" value={value()} mono />}</Show>
        </dl>
      </section>
    </Show>
  );
}

/**
 * Right dock of the Scanners screen for one project: a header with the name and status, then an
 * Overview tab (findings by severity, engines, warnings, scan details) and a Log tab with the event log. `embedded`
 * is the shell dock tab, which has its own close button and fills the tab; otherwise it is the drawer of the
 * list/dock layout. Without `tab` the dock keeps its own tab, starting on Overview.
 */
export function ScanDock(props: ScanItemProps & { embedded?: boolean; tab?: ScanDockTab; onTabChange?: (tab: ScanDockTab) => void }) {
  const item = scanItem(props);
  const events = () => props.run?.events ?? [];
  const [ownTab, setOwnTab] = createSignal<ScanDockTab>("overview");
  const tab = () => props.tab ?? ownTab();
  const setTab = (next: ScanDockTab) => {
    setOwnTab(next);
    props.onTabChange?.(next);
  };
  // Showing the log asks for the stored log of a scan that finished before this page loaded.
  createEffect(on(tab, (current) => current === "log" && props.onOpenLog?.(item.path())));
  return (
    <div data-part="scan-dock" class={cn("flex flex-col text-[13px]", props.embedded ? "min-h-full flex-1" : "h-full min-h-0")}>
      <header class={cn("flex min-w-0 flex-col gap-2.5 px-4 pt-4 pb-3", !props.embedded && "pr-12")}>
        <div class="flex min-w-0 items-start gap-2.5">
          <RowIcon row={props.row} size={28} />
          <span class="flex min-w-0 flex-1 flex-col">
            <h2 class="m-0 truncate text-[14px] leading-5 font-semibold text-foreground">{item.name()}</h2>
            <span class="truncate font-mono text-[11px] text-muted-foreground" title={item.path()}>
              {item.path()}
            </span>
          </span>
        </div>
        <StatusLine item={item} />
        <Show when={item.summary().error}>
          <p data-part="error" class="m-0 break-words text-[12px] text-danger">
            {item.summary().error}
          </p>
        </Show>
        <Show when={props.message}>
          <p role="alert" data-part="message" class="m-0 text-[12px] text-danger">
            {props.message}
          </p>
        </Show>
      </header>
      <TabsRoot
        value={tab()}
        onChange={(id) => setTab(id as ScanDockTab)}
        aria-label="Scan details"
        class="min-h-0 flex-1 gap-0"
      >
        <TabsList class="mx-4 mb-3 self-start">
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="log" class="gap-1.5">
            Log
            <Show when={item.busy()}>
              <span aria-hidden="true" class="size-1.5 rounded-full bg-foreground animate-pulse" />
            </Show>
            <Show when={!item.busy() && events().length > 0}>
              <span class="text-[11px] tabular-nums text-muted-foreground">{events().length}</span>
            </Show>
          </TabsTrigger>
        </TabsList>
        <TabsContent value="overview" class="flex flex-col pb-4">
          <FindingsSection item={item} />
          <EnginesSection item={item} dock={props} />
          <WarningsSection warnings={item.root()?.warnings ?? []} />
          <DetailsSection item={item} />
        </TabsContent>
        <TabsContent value="log" class="flex min-h-0 flex-1 flex-col border-t border-hairline px-4 py-3">
          <Show
            when={events().length > 0}
            fallback={
              <div data-part="no-log" class="flex flex-col items-center gap-2 px-4 py-10 text-center">
                <ScrollText size={18} aria-hidden="true" class="text-icon-muted" />
                <p class={MUTED}>
                  {props.loadingLog
                    ? "Loading the scan log…"
                    : item.busy()
                      ? "Waiting for the first log lines…"
                      : "Log lines appear here while a scan runs."}
                </p>
              </div>
            }
          >
            <LogView events={events()} class={props.embedded ? "min-h-64 flex-1" : "h-[55vh]"} />
          </Show>
        </TabsContent>
      </TabsRoot>
    </div>
  );
}
