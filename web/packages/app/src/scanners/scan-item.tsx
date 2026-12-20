import { Badge, Button, Icon, Progress, Switch, cn, type BadgeVariant } from "@bellucode/ui";
import { A } from "@solidjs/router";
import { LoaderCircle, Play } from "lucide-solid";
import { For, Show } from "solid-js";
import { ProjectIcon } from "../projects/project-icon";
import type { Engine, ScanRoot } from "./engine-logic";
import { rowSummary, type Row, type RowSummary } from "./rows";
import type { RunState } from "./run-state";

const SEVERITY_VARIANT: Record<string, BadgeVariant> = {
  critical: "sev-critical",
  high: "sev-high",
  medium: "sev-medium",
  low: "sev-low",
  info: "sev-info",
};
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

/** Findings total and severity chips, linked to the Findings page when the root has an asset id. */
export function SeverityChips(props: { summary: RowSummary; assetId?: string }) {
  return (
    <Show when={props.summary.total > 0}>
      <span class="flex min-w-0 flex-wrap items-center gap-1.5">
        <Show
          when={props.assetId}
          fallback={
            <span data-part="total" class="text-[12px] tabular-nums text-muted-foreground">
              {props.summary.total} findings
            </span>
          }
        >
          {(id) => (
            <A href={findingsHref(id())} data-part="total" class={cn(LINK, "text-[12px] tabular-nums text-muted-foreground hover:text-foreground")}>
              {props.summary.total} {props.summary.total === 1 ? "finding" : "findings"}
            </A>
          )}
        </Show>
        <For each={props.summary.chips}>
          {(chip) => (
            <Show
              when={props.assetId}
              fallback={
                <Badge variant={SEVERITY_VARIANT[chip.severity] ?? "outline"} data-severity={chip.severity} class="tabular-nums">
                  {chip.count}
                </Badge>
              }
            >
              {(id) => (
                <A
                  href={findingsHref(id())}
                  aria-label={`${chip.count} ${SEVERITY_LABEL[chip.severity] ?? chip.severity}`}
                  data-severity={chip.severity}
                  class={LINK}
                >
                  <Badge variant={SEVERITY_VARIANT[chip.severity] ?? "outline"} class="tabular-nums">
                    {chip.count}
                  </Badge>
                </A>
              )}
            </Show>
          )}
        </For>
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
      <Button size="sm" disabled={!props.item.canScan()} onClick={() => props.onScan(props.item.path())}>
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
        status() === "done" && "[&>[data-slot=progress-indicator]]:bg-success",
        props.class,
      )}
    />
  );
}
