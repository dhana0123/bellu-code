import { Badge, Button, HoverCard, HoverCardContent, HoverCardTrigger, Icon, Progress, Switch, Tooltip, TooltipContent, TooltipTrigger, cn } from "@bellucode/ui";
import { A } from "@solidjs/router";
import { LoaderCircle, Play } from "lucide-solid";
import { For, Show } from "solid-js";
import { SIGNAL_DOT } from "../findings/list";
import { SeverityBar, type SeverityCounts } from "../findings/overview";
import { ProjectIcon } from "../projects/project-icon";
import type { Engine, ScanRoot } from "./engine-logic";
import { rowSummary, type Row, type RowSummary } from "./rows";
import type { RunState } from "./run-state";

const SEVERITY_LABEL: Record<string, string> = {
  critical: "Critical",
  high: "High",
  medium: "Medium",
  low: "Low",
  info: "Info",
};
const NO_ROOT_SWITCH = "Starts when the project is first scanned";
const LINK =
  "rounded-md transition-opacity duration-120 hover:opacity-80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

/** Short relative time such as "5m ago"; the date for entries older than a week. Empty for an unreadable time. */
export function relativeTime(iso: string, now: number = Date.now()): string {
  const at = Date.parse(iso);
  if (!Number.isFinite(at)) return "";
  const sec = Math.max(0, Math.round((now - at) / 1000));
  if (sec < 60) return "just now";
  if (sec < 3600) return `${Math.floor(sec / 60)}m ago`;
  if (sec < 86400) return `${Math.floor(sec / 3600)}h ago`;
  if (sec < 7 * 86400) return `${Math.floor(sec / 86400)}d ago`;
  return new Date(at).toLocaleDateString();
}

/** The Findings page address filtered to one asset. */
export const findingsHref = (assetId: string) => `/security/findings?asset=${encodeURIComponent(assetId)}`;

const folderName = (path: string) => path.split(/[\\/]/).filter(Boolean).at(-1) ?? path;
export const rowPath = (row: Row) => (row.kind === "project" ? row.project.root : row.root.path);
export const rowName = (row: Row) => (row.kind === "project" ? row.project.name : folderName(row.root.path));

/**
 * Value of the progress bar: the stream or stored percent while running, nothing (indeterminate) while queued or
 * running without a percent, 100 after a finished scan and 0 before the first one.
 */
export function barValue(summary: RowSummary, run: RunState | undefined): number | undefined {
  if (summary.status === "queued") return undefined;
  if (summary.status === "running") return run?.percent ?? summary.percent;
  if (summary.status === "done" || summary.status === "failed") return 100;
  return 0;
}

/** Everything a row and the dock need for one scan root. */
export interface ScanItemProps {
  row: Row;
  /** Engines that can run for this project, in picker order. */
  engines: readonly Engine[];
  /** Checked engines. */
  selected: readonly Engine[];
  /** A trigger request for this row is in flight. */
  starting?: boolean;
  /** bellu-scan is unavailable: every Scan button is disabled. */
  unavailable?: boolean;
  /** Message of the last trigger or auto-scan outcome. */
  message?: string;
  /** What the progress stream reported for the running scan. */
  run?: RunState;
  /** The stored log of this row's last scan is being read. */
  loadingLog?: boolean;
  /** The log was opened: read the stored log of a finished scan that has no events in memory. */
  onOpenLog?: (path: string) => void;
  onScan: (path: string) => void;
  onToggleEngine: (path: string, engine: Engine, on: boolean) => void;
  onAutoScan: (path: string, value: boolean) => void;
}

/** Derived values shared by the row and the dock. */
export function scanItem(props: ScanItemProps) {
  const root = (): ScanRoot | undefined => props.row.root;
  const path = () => rowPath(props.row);
  const name = () => rowName(props.row);
  const missing = () => props.row.kind === "project" && props.row.project.missing;
  const summary = () => rowSummary(root());
  const busy = () => summary().status === "queued" || summary().status === "running";
  const percent = () => (summary().status === "running" ? (props.run?.percent ?? summary().percent) : undefined);
  const lastScan = () => {
    const at = summary().lastScanAt;
    return at ? relativeTime(at) : "";
  };
  const canScan = () => !missing() && !busy() && !props.starting && !props.unavailable && props.selected.length > 0;
  return { root, path, name, missing, summary, busy, percent, lastScan, canScan };
}
export type ScanItem = ReturnType<typeof scanItem>;

/** Project icon, or a folder icon for a scan root that matches no project. */
export function RowIcon(props: { row: Row; size?: 16 | 20 | 28 }) {
  return (
    <Show
      when={props.row.kind === "project" && props.row.project}
      fallback={<Icon name="folder" size={props.size ?? 16} class="shrink-0 text-icon-muted" />}
    >
      {(project) => <ProjectIcon hue={project().hue} name={project().name} size={props.size ?? 20} class="shrink-0" />}
    </Show>
  );
}

/** Status line: status, live percent, last scan time and the partial badge. */
export function StatusLine(props: { item: ScanItem }) {
  return (
    <span class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-[12px] text-muted-foreground">
      <Show when={props.item.missing()} fallback={<span data-part="status">{props.item.summary().label}</span>}>
        <span data-part="status">Folder not found</span>
      </Show>
      <Show when={props.item.percent() !== undefined}>
        <span data-part="percent" class="tabular-nums">
          {props.item.percent()}%
        </span>
      </Show>
      <Show when={props.item.lastScan()}>
        <span data-part="time">{props.item.lastScan()}</span>
      </Show>
      <Show when={props.item.summary().partial}>
        <Badge variant="warning" class="px-1.5 py-0 text-[11px] font-normal">
          Partial
        </Badge>
      </Show>
    </span>
  );
}

const SQUARE_TONE: Record<string, string> = {
  critical: "bg-sev-critical text-sev-critical-foreground",
  high: "bg-sev-high text-sev-high-foreground",
  medium: "bg-sev-medium text-sev-medium-foreground",
  low: "bg-sev-low text-sev-low-foreground",
  info: "bg-sev-info text-sev-info-foreground",
};

const ORDER = ["critical", "high", "medium", "low", "info"] as const;
/**
 * One gray chip with the total number of findings of the last scan. Hovering or focusing it opens the same breakdown
 * as the Findings overview: the total, a bar split by severity and the count of each severity. With an asset id the
 * chip links to that project's findings.
 */
export function SeverityChips(props: { summary: RowSummary; assetId?: string }) {
  const total = () => props.summary.total;
  const label = () => `${total()} ${total() === 1 ? "finding" : "findings"}`;
  const counts = (): SeverityCounts => {
    const out: SeverityCounts = { critical: 0, high: 0, medium: 0, low: 0, info: 0 };
    for (const c of props.summary.chips) if (c.severity in out) out[c.severity as keyof SeverityCounts] += c.count;
    return out;
  };
  const chip =
    "inline-flex h-5 min-w-5 items-center justify-center rounded-[5px] border border-hairline bg-layer-3 px-1.5 text-[11px] leading-none font-semibold tabular-nums text-foreground";
  return (
    <Show when={total() > 0}>
      <span role="group" aria-label={label()} data-part="total" class="flex shrink-0 items-center">
        <HoverCard placement="bottom-end">
          <Show
            when={props.assetId}
            fallback={
              <HoverCardTrigger as="span" tabIndex={0} aria-label={label()} class={chip}>
                {total()}
              </HoverCardTrigger>
            }
          >
            {(id) => (
              <HoverCardTrigger as={A} href={findingsHref(id())} aria-label={label()} class={cn(chip, LINK)}>
                {total()}
              </HoverCardTrigger>
            )}
          </Show>
          <HoverCardContent aria-label="Findings overview" class="w-64 p-0">
            <div data-slot="overview" class="flex flex-col text-[13px]">
              <div class="flex items-baseline justify-between px-3 pt-3 pb-2">
                <span class="text-[12px] font-medium text-muted-foreground">Last scan</span>
                <span class="text-[15px] font-semibold tabular-nums text-foreground">{total()}</span>
              </div>
              <SeverityBar counts={counts()} total={total()} class="mx-3 mb-2 w-auto" />
              <ul aria-label="By severity" class="m-0 flex list-none flex-col px-1 pb-1">
                <For each={ORDER}>
                  {(severity) => (
                    <li data-overview-severity={severity} class="flex h-7 items-center gap-2 rounded-md px-2">
                      <span aria-hidden="true" class={cn("size-2 shrink-0 rounded-full", SIGNAL_DOT[severity])} />
                      <span class="flex-1 text-foreground">{SEVERITY_LABEL[severity]}</span>
                      <span class="tabular-nums text-muted-foreground">{counts()[severity]}</span>
                    </li>
                  )}
                </For>
              </ul>
            </div>
          </HoverCardContent>
        </HoverCard>
      </span>
    </Show>
  );
}

/** Auto-scan switch and Scan button. The engines are chosen in the row's expanded panel. */
export function ScanControls(props: ScanItemProps & { item: ScanItem }) {
  return (
    <span class="flex shrink-0 items-center gap-1.5">
      <Switch
        checked={props.item.root() ? props.item.root()!.autoScan === true : true}
        disabled={!props.item.root()}
        aria-label={props.item.root() ? `Auto-scan ${props.item.name()}` : NO_ROOT_SWITCH}
        onChange={(value) => props.onAutoScan(props.item.path(), value)}
      />
      <Button
        size="sm"
        class="bg-foreground text-background hover:bg-foreground/90 disabled:opacity-40"
        disabled={!props.item.canScan()} onClick={() => props.onScan(props.item.path())}>
        <Show when={props.item.busy() || props.starting} fallback={<Play size={13} />}>
          <LoaderCircle size={13} class="animate-spin" />
        </Show>
        Scan
      </Button>
    </span>
  );
}

/** Progress bar of a row, labelled with the row name; green after a finished scan, red after a failed one. */
export function ScanBar(props: { item: ScanItem; run?: RunState; class?: string }) {
  const status = () => props.item.summary().status;
  return (
    <Progress
      aria-label={`Scan progress of ${props.item.name()}`}
      data-status={status()}
      value={barValue(props.item.summary(), props.run)}
      class={cn(
        "h-1.5 bg-layer-3",
        status() === "failed" && "[&>[data-slot=progress-indicator]]:bg-danger",
        status() !== "failed" && "[&>[data-slot=progress-indicator]]:bg-foreground/80",
        props.class,
      )}
    />
  );
}
