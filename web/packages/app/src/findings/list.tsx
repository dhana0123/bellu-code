import {
  Button,
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
  Skeleton,
  cn,
} from "@bellucode/ui";
import { ChevronRight, Circle, CircleAlert, CircleCheck, CircleDot, CircleSlash, Eye, EyeOff, Sparkles } from "lucide-solid";
import { For, Show, createSignal, type JSX } from "solid-js";
import { groupRows, shortAge, shortId, SEVERITY_LABEL, STATUS_LABEL, type GroupBy } from "./groups";
import type { Finding, Severity, Status } from "./store";

const STATUS_ICON: Record<Status, (props: { class?: string }) => JSX.Element> = {
  open: (p) => <Circle size={14} class={cn("text-muted-foreground", p.class)} />,
  in_progress: (p) => <CircleDot size={14} class={cn("text-warning-foreground", p.class)} />,
  accepted_risk: (p) => <CircleAlert size={14} class={cn("text-info-foreground", p.class)} />,
  ignored: (p) => <CircleSlash size={14} class={cn("text-fg-faint", p.class)} />,
  completed: (p) => <CircleCheck size={14} class={cn("text-success-foreground", p.class)} />,
  resolved: (p) => <CircleCheck size={14} class={cn("text-success-foreground", p.class)} />,
};

/** Status icon with the status as its accessible name; unknown statuses get the open circle. */
export function StatusIcon(props: { status: string; class?: string }) {
  const known = () => (props.status in STATUS_ICON ? (props.status as Status) : "open");
  return (
    <span role="img" aria-label={STATUS_LABEL[known()]} data-status={props.status} class="inline-flex shrink-0">
      {STATUS_ICON[known()]({ class: props.class })}
    </span>
  );
}

/** Palette signal colours: red for high, yellow for medium, green for low. */
const BAR_TONE: Record<Exclude<Severity, "critical">, string> = {
  high: "bg-signal-high",
  medium: "bg-signal-medium",
  low: "bg-signal-low",
  info: "bg-signal-info",
};
/** Dot colour of each severity, for legends such as the overview card. */
export const SIGNAL_DOT: Record<Severity, string> = {
  critical: "bg-signal-critical",
  high: "bg-signal-high",
  medium: "bg-signal-medium",
  low: "bg-signal-low",
  info: "bg-signal-info",
};
const FILLED: Record<Exclude<Severity, "critical">, number> = { high: 3, medium: 2, low: 1, info: 0 };
const BAR_HEIGHT = ["h-1", "h-2", "h-3"];

/** Severity as signal bars (high three, medium two, low one, info none) and a filled alert square for critical. */
export function SeverityIcon(props: { severity: Severity }) {
  return (
    <span
      role="img"
      aria-label={SEVERITY_LABEL[props.severity] ?? props.severity}
      data-badge="severity"
      data-severity={props.severity}
      class="inline-flex size-3.5 shrink-0 items-end justify-center"
    >
      <Show
        when={props.severity !== "critical"}
        fallback={
          <span class="flex size-3.5 items-center justify-center rounded-[3px] bg-signal-critical text-[10px] font-bold leading-none text-primary-foreground">
            !
          </span>
        }
      >
        <span class="flex items-end gap-px">
          <For each={BAR_HEIGHT}>
            {(height, i) => (
              <span
                class={cn(
                  "w-[3px] rounded-[1px]",
                  height,
                  i() < (FILLED[props.severity as Exclude<Severity, "critical">] ?? 0)
                    ? BAR_TONE[props.severity as Exclude<Severity, "critical">]
                    : "bg-signal-info/60",
                )}
              />
            )}
          </For>
        </span>
      </Show>
    </span>
  );
}

/** Where the finding is: the first file or package evidence, else nothing. */
export function location(finding: Finding): string {
  const entry = finding.evidence.find((e) => e.kind === "file") ?? finding.evidence[0];
  if (!entry) return "";
  return entry.line ? `${entry.ref}:${entry.line}` : entry.ref;
}

/** What the row menu can do; each is optional, so a list without actions shows only View. */
export interface RowActions {
  onFix?: (finding: Finding) => void;
  /** Sets a status; `open` reopens an ignored or closed finding. */
  onStatus?: (finding: Finding, status: "ignored" | "resolved" | "completed" | "open") => void;
}

function FindingRow(props: { finding: Finding; selected: boolean; onOpen: (finding: Finding) => void } & RowActions) {
  const where = () => location(props.finding);
  const tag = () => props.finding.category || props.finding.ruleId;
  const ignored = () => props.finding.status === "ignored";
  const closed = () => props.finding.status === "resolved";
  const completed = () => props.finding.status === "completed";
  return (
    <ContextMenu>
      <ContextMenuTrigger
        as="li"
        data-finding={props.finding.id}
        data-selected={props.selected ? "true" : undefined}
        aria-current={props.selected ? "true" : undefined}
        tabindex={0}
        onClick={() => props.onOpen(props.finding)}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            props.onOpen(props.finding);
          }
        }}
        class={cn(
          "flex h-10 cursor-pointer items-center gap-3 border-b border-hairline px-4 text-[13px] transition-colors duration-120 last:border-b-0",
          "hover:bg-hover/60 focus-visible:bg-hover focus-visible:outline-none",
          props.selected && "bg-selected",
        )}
      >
        <SeverityIcon severity={props.finding.severity} />
        <span data-slot="id" class="w-[4.5rem] shrink-0 font-mono text-[12px] text-muted-foreground">
          {shortId(props.finding.id)}
        </span>
        <StatusIcon status={props.finding.status} />
        <span data-slot="title" class="min-w-0 flex-1 truncate text-foreground" title={props.finding.title}>
          {props.finding.title}
        </span>
        <Show when={where()}>
          <span data-slot="location" class="hidden max-w-56 truncate font-mono text-[11px] text-muted-foreground xl:inline" title={where()}>
            {where()}
          </span>
        </Show>
        <Show when={tag()}>
          <span
            data-slot="tag"
            class="max-w-40 shrink-0 truncate rounded-md border border-hairline px-1.5 py-0.5 text-[11px] leading-4 text-muted-foreground"
            title={tag()}
          >
            {tag()}
          </span>
        </Show>
        <span data-slot="age" class="w-8 shrink-0 text-right text-[12px] tabular-nums text-muted-foreground" title={props.finding.lastSeen}>
          {shortAge(props.finding.lastSeen)}
        </span>
      </ContextMenuTrigger>
      <ContextMenuContent class="w-52" aria-label={`Actions for ${props.finding.title}`}>
        <ContextMenuItem class={MENU_ITEM} disabled={!props.onFix} onSelect={() => props.onFix?.(props.finding)}>
          <Sparkles size={14} class="text-icon-muted" />
          <span class="flex-1">Fix with Bellu Code</span>
        </ContextMenuItem>
        <ContextMenuItem class={MENU_ITEM} onSelect={() => props.onOpen(props.finding)}>
          <Eye size={14} class="text-icon-muted" />
          <span class="flex-1">View</span>
        </ContextMenuItem>
        <ContextMenuSeparator />
        <ContextMenuItem
          class={MENU_ITEM}
          disabled={!props.onStatus}
          onSelect={() => props.onStatus?.(props.finding, ignored() ? "open" : "ignored")}
        >
          <EyeOff size={14} class="text-icon-muted" />
          <span class="flex-1">{ignored() ? "Stop ignoring" : "Ignore"}</span>
        </ContextMenuItem>
        <ContextMenuItem
          class={MENU_ITEM}
          disabled={!props.onStatus}
          onSelect={() => props.onStatus?.(props.finding, closed() ? "open" : "resolved")}
        >
          <CircleCheck size={14} class="text-icon-muted" />
          <span class="flex-1">{closed() ? "Reopen" : "Close"}</span>
        </ContextMenuItem>
        <ContextMenuItem
          class={MENU_ITEM}
          disabled={!props.onStatus}
          onSelect={() => props.onStatus?.(props.finding, completed() ? "open" : "completed")}
        >
          <CircleCheck size={14} class="text-icon-muted" />
          <span class="flex-1">{completed() ? "Reopen" : "Complete"}</span>
        </ContextMenuItem>
      </ContextMenuContent>
    </ContextMenu>
  );
}

/** Same item spacing as the composer menus. */
const MENU_ITEM = "gap-2 text-[13px]";

export function FindingsList(props: {
  rows: readonly Finding[];
  groupBy?: GroupBy;
  hiddenInfo: number;
  loading: boolean;
  /** No rows and no filters: the workspace has no findings. */
  firstRun: boolean;
  hasMore: boolean;
  truncated: boolean;
  selected?: string;
  onOpen: (finding: Finding) => void;
  onMore: () => void;
} & RowActions) {
  const [collapsed, setCollapsed] = createSignal<ReadonlySet<string>>(new Set());
  const toggle = (key: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  const groups = () => groupRows(props.rows, props.groupBy ?? "status");
  return (
    <div data-slot="findings-list" class="flex flex-col">
      <Show
        when={props.rows.length > 0}
        fallback={
          <Show
            when={props.loading}
            fallback={
              <p data-slot="empty" class="py-12 text-center text-[13px] text-muted-foreground">
                {props.firstRun ? "No findings yet. Run a scan to find issues." : "No findings match the filters."}
              </p>
            }
          >
            <div data-slot="skeleton" role="status" aria-label="Loading findings" class="flex flex-col gap-2 p-4">
              <For each={[0, 1, 2, 3, 4]}>{() => <Skeleton class="h-8 w-full" />}</For>
            </div>
          </Show>
        }
      >
        <For each={groups()}>
          {(group) => {
            const open = () => !collapsed().has(group.key);
            return (
              <section data-group={group.key} aria-label={group.label}>
                <button
                  type="button"
                  aria-expanded={open()}
                  onClick={() => toggle(group.key)}
                  class="sticky top-0 z-[1] flex h-9 w-full items-center gap-2 border-b border-hairline bg-layer-2 px-2 text-left text-[13px] font-medium text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
                >
                  <ChevronRight size={12} class={cn("shrink-0 text-icon-muted transition-transform duration-120", open() && "rotate-90")} />
                  <Show when={group.status}>{(status) => <StatusIcon status={status()} />}</Show>
                  <Show when={group.severity}>{(severity) => <SeverityIcon severity={severity()} />}</Show>
                  <span>{group.label}</span>
                  <span class="tabular-nums text-muted-foreground">{group.rows.length}</span>
                </button>
                <Show when={open()}>
                  <ul class="m-0 list-none p-0">
                    <For each={group.rows}>
                      {(finding) => (
                        <FindingRow
                          finding={finding}
                          selected={props.selected === finding.id}
                          onOpen={props.onOpen}
                          onFix={props.onFix}
                          onStatus={props.onStatus}
                        />
                      )}
                    </For>
                  </ul>
                </Show>
              </section>
            );
          }}
        </For>
      </Show>
      <div class="flex flex-col items-start gap-2 px-4 py-3 empty:hidden">
        <Show when={props.hiddenInfo > 0}>
          <p data-slot="hidden-info" class="text-[12px] text-muted-foreground">
            {props.hiddenInfo} info findings hidden. Choose Info in Filter to show them.
          </p>
        </Show>
        <Show when={props.truncated}>
          <p data-slot="truncated" class="text-[12px] text-muted-foreground">
            The server stopped early, so the list is incomplete.
          </p>
        </Show>
        <Show when={props.hasMore}>
          <Button size="sm" variant="outline" disabled={props.loading} onClick={props.onMore}>
            {props.loading ? "Loading…" : "Load more"}
          </Button>
        </Show>
      </div>
    </div>
  );
}
