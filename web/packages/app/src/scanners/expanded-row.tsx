import { cn } from "@bellucode/ui";
import { For, Show } from "solid-js";
import { ENGINE_NAME } from "./engines";
import { ENGINES, engineState, isEngine, type Engine, type EngineState, type ScanRoot } from "./engine-logic";
import type { RunState } from "./run-state";
const STATE_LABEL: Record<Exclude<EngineState, "idle">, string> = {
  waiting: "Waiting",
  running: "Running",
  ran: "Ran",
  skipped: "Skipped",
  failed: "Failed",
};
const STATE_TONE: Record<Exclude<EngineState, "idle">, string> = {
  waiting: "bg-fg-faint",
  running: "bg-info animate-pulse",
  ran: "bg-success",
  skipped: "bg-fg-faint",
  failed: "bg-danger",
};
interface EngineLine {
  name: string;
  state: Exclude<EngineState, "idle">;
  reason?: string;
}
const KNOWN = new Set<string>(["waiting", "running", "ran", "skipped", "failed"]);
const nameOf = (name: string) => (isEngine(name) ? ENGINE_NAME[name] : name);
/**
 * One line per engine. While the scan is live, the stream state decides (waiting, running, then the end status).
 * Otherwise the lines are the engines of the latest scan with their stored status and reason.
 */
export function engineLines(
  root: ScanRoot | undefined,
  run: RunState | undefined,
  planned: readonly Engine[],
): EngineLine[] {
  const live = root?.status === "queued" || root?.status === "running";
  const stored = new Map((root?.engines ?? []).map((item) => [item.name, item]));
  if (live) {
    const names = new Set<string>([...planned, ...(run?.started ?? []), ...Object.keys(run?.ended ?? {})]);
    const lines: EngineLine[] = [];
    for (const engine of ENGINES) {
      if (!names.has(engine)) continue;
      const state = engineState(engine, root, run, planned.includes(engine));
      if (state === "idle") continue;
      const reason = [...(run?.events ?? [])].reverse().find((e) => e.engine === engine && e.kind === "engine_end")?.reason;
      lines.push({ name: engine, state, reason });
    }
    return lines;
  }
  return (root?.engines ?? []).map((item) => ({
    name: item.name,
    state: (KNOWN.has(item.status) ? item.status : "skipped") as EngineLine["state"],
    reason: stored.get(item.name)?.reason || undefined,
  }));
}
/** The text of one stream event for the log. */
export const eventText = (e: { kind: string; engine?: string; file?: string; status?: string; reason?: string; message?: string }) =>
  [e.kind, e.engine, e.status, e.file, e.reason, e.message].filter(Boolean).join(" ");
export interface ExpandedRowProps {
  id?: string;
  root?: ScanRoot;
  /** What the progress stream reported for the running scan. */
  run?: RunState;
  /** Engines checked for the next or current run. */
  planned: readonly Engine[];
  /** Replaces the container classes (the dock uses no border or tint). */
  class?: string;
  /** Replaces the height limit of the event log. */
  logClass?: string;
}
/** Detail of one project row: engine lines with reasons, warnings, tool, rule pack and data source, and the event log. */
export function ExpandedRow(props: ExpandedRowProps) {
  const lines = () => engineLines(props.root, props.run, props.planned);
  const meta = () =>
    [
      props.root?.toolVersion ? `Tool ${props.root.toolVersion}` : "",
      props.root?.rulePackVersion ? `Rule pack ${props.root.rulePackVersion}` : "",
      props.root?.dataSource ? `Data source ${props.root.dataSource}` : "",
    ].filter(Boolean);
  const warnings = () => props.root?.warnings ?? [];
  const events = () => props.run?.events ?? [];
  return (
    <div
      id={props.id}
      data-part="detail"
      class={props.class ?? "flex flex-col gap-3 border-t border-hairline bg-layer-2/40 px-3 py-3 text-[13px]"}
    >
      <Show
        when={lines().length > 0}
        fallback={<p class="text-[12px] text-muted-foreground">No engine results yet.</p>}
      >
        <ul aria-label="Engine results" class="flex flex-col gap-1.5">
          <For each={lines()}>
            {(line) => (
              <li data-engine={line.name} data-state={line.state} class="flex min-w-0 items-baseline gap-2">
                <span aria-hidden="true" class={cn("size-1.5 shrink-0 translate-y-[-1px] rounded-full", STATE_TONE[line.state])} />
                <span class="shrink-0 text-foreground">{nameOf(line.name)}</span>
                <span class="shrink-0 text-muted-foreground">{STATE_LABEL[line.state]}</span>
                <Show when={line.reason}>
                  <span class="min-w-0 truncate text-[12px] text-muted-foreground" title={line.reason}>
                    {line.reason}
                  </span>
                </Show>
              </li>
            )}
          </For>
        </ul>
      </Show>
      <Show when={warnings().length > 0}>
        <ul aria-label="Warnings" class="flex flex-col gap-1 text-[12px] text-warning">
          <For each={warnings()}>{(warning) => <li class="break-words">{warning}</li>}</For>
        </ul>
      </Show>
      <Show when={meta().length > 0}>
        <p data-part="meta" class="text-[12px] text-muted-foreground">
          {meta().join(" · ")}
        </p>
      </Show>
      <Show when={events().length > 0}>
        <ol
          role="log"
          aria-label="Scan events"
          class={cn(
            "flex flex-col gap-0.5 overflow-y-auto rounded-md border border-hairline bg-layer-1 px-2 py-1.5 font-mono text-[11px] text-muted-foreground",
            props.logClass ?? "max-h-48",
          )}
        >
          <For each={events()}>
            {(event) => (
              <li class="truncate" title={eventText(event)}>
                {eventText(event)}
              </li>
            )}
          </For>
        </ol>
      </Show>
    </div>
  );
}
