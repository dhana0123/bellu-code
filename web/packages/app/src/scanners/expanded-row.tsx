import { cn } from "@bellucode/ui";
import { For, Show } from "solid-js";
import { ENGINE_NAME } from "./engines";
import { ENGINES, engineState, isEngine, type Engine, type EngineState, type ScanRoot } from "./engine-logic";
import type { RunState } from "./run-state";
import { LogView } from "./scan-log";
const STATE_LABEL: Record<Exclude<EngineState, "idle">, string> = {
  waiting: "Waiting",
  running: "Running",
  ran: "Ran",
  skipped: "Skipped",
  failed: "Failed",
};
const STATE_TONE: Record<Exclude<EngineState, "idle">, string> = {
  waiting: "bg-fg-faint",
  running: "bg-foreground animate-pulse",
  ran: "bg-success-foreground",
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
export { eventText } from "./scan-log";
export interface ExpandedRowProps {
  id?: string;
  root?: ScanRoot;
  /** What the progress stream reported for the running scan. */
  run?: RunState;
  /** Engines checked for the next or current run. */
  planned: readonly Engine[];
  /** Replaces the container classes (the dock uses no border or tint). */
  class?: string;
  /** Replaces the height of the event log. */
  logClass?: string;
  /** Leaves the event log out; the caller shows it. */
  hideLog?: boolean;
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
        <section class="flex flex-col gap-1.5">
          <h3 class="text-[11px] font-medium uppercase tracking-wide text-fg-faint">Engines</h3>
          <ul aria-label="Engine results" class="flex flex-col">
            <For each={lines()}>
              {(line) => (
                <li
                  data-engine={line.name}
                  data-state={line.state}
                  class="flex min-w-0 flex-col gap-0.5 border-b border-hairline py-1.5 last:border-b-0"
                >
                  <span class="flex min-w-0 items-center gap-2">
                    <span aria-hidden="true" class={cn("size-1.5 shrink-0 rounded-full", STATE_TONE[line.state])} />
                    <span class="min-w-0 flex-1 truncate text-foreground">{nameOf(line.name)}</span>
                    <span class="shrink-0 text-[12px] text-muted-foreground">{STATE_LABEL[line.state]}</span>
                  </span>
                  <Show when={line.reason}>
                    <span class="break-words pl-3.5 text-[12px] text-muted-foreground">{line.reason}</span>
                  </Show>
                </li>
              )}
            </For>
          </ul>
        </section>
      </Show>
      <Show when={warnings().length > 0}>
        <section class="flex flex-col gap-1.5">
          <h3 class="text-[11px] font-medium uppercase tracking-wide text-fg-faint">Warnings</h3>
          <ul
            aria-label="Warnings"
            class="flex flex-col divide-y divide-hairline overflow-hidden rounded-md bg-warning text-warning-foreground"
          >
            <For each={warnings()}>
              {(warning) => (
                <li class="break-words px-2.5 py-1.5 font-mono text-[11.5px] leading-snug">
                  {warning.replace(/^bellu-scan warning /, "")}
                </li>
              )}
            </For>
          </ul>
        </section>
      </Show>
      <Show when={meta().length > 0}>
        <p data-part="meta" class="border-t border-hairline pt-3 text-[11.5px] text-fg-faint">
          {meta().join(" · ")}
        </p>
      </Show>
      <Show when={!props.hideLog && events().length > 0}>
        <LogView events={events()} class={props.logClass ?? "h-48"} />
      </Show>
    </div>
  );
}
