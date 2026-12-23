import type { Part } from "@bellucode/client";
import { cn, IsoLoader } from "@bellucode/ui";
import { ChevronRight } from "lucide-solid";
import { createMemo, createSignal, For, Show } from "solid-js";
import { useExpansion } from "../logic/expansion";
import { failedCount, summarize } from "../logic/tool-summary";
import { PartRow } from "../part-row";
import { describePart } from "../parts";
import type { ToolView } from "./registry";
import { ToolErrorCard } from "./tool-error-card";

const toolView = (part: Part): ToolView | undefined => {
  const view = describePart(part);
  return view.kind === "tool" ? view : undefined;
};

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** Summary of a mixed run: tool counts through `summarize`, then thought and notice counts. */
export function groupSummary(parts: readonly Part[]): string {
  const tools = parts.map(toolView).filter((v): v is ToolView => v !== undefined);
  const thoughts = parts.filter((p) => p.type === "reasoning").length;
  const notices = parts.filter((p) => p.type === "notice" || p.type === "compaction").length;
  const segments = [summarize(tools)].filter((s) => s !== "");
  if (thoughts > 0) segments.push(plural(thoughts, "thought", "thoughts"));
  if (notices > 0) segments.push(plural(notices, "notice", "notices"));
  return segments.join(" · ");
}

/** Key of a group's open state in the expansion memory: the group is keyed by its first part. */
const memoryKey = (parts: readonly Part[]) => `group:${parts[0]?.id ?? ""}`;

/**
 * Collapsed summary of a run of two or more `grouped` parts (tools, thoughts, notices). The open signal lives here and
 * is remembered per session view; children render through the Timeline's `PartRow` keyed by part id, so neither this
 * group nor its children lose state when parts update while a tool runs.
 */
export function ToolGroup(props: { parts: readonly Part[]; streaming?: boolean }) {
  const memory = useExpansion();
  const [open, setOpenSignal] = createSignal(memory?.get(memoryKey(props.parts)) ?? false);
  const setOpen = (value: boolean) => {
    setOpenSignal(value);
    memory?.set(memoryKey(props.parts), value);
  };
  const views = createMemo(() => props.parts.map(toolView).filter((v): v is ToolView => v !== undefined));
  const summary = () => groupSummary(props.parts);
  const failed = () => failedCount(views());
  const running = () => views().find((v) => v.status === "running");
  const failedViews = createMemo(() => views().filter((v) => v.status === "error"));
  const ids = createMemo(() => props.parts.filter((p) => toolView(p)?.status !== "error").map((p) => p.id));
  const partFor = (id: string) => props.parts.find((p) => p.id === id);
  return (
    <div data-part="tool-group" data-tool-group data-state={open() ? "open" : "closed"} class="rounded-lg border border-hairline bg-layer-1 text-foreground">
      <div class="flex items-center gap-2 pe-3">
        <button
          type="button"
          aria-expanded={open()}
          onClick={() => setOpen(!open())}
          class="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ChevronRight class={cn("size-4 shrink-0 transition-transform duration-150", open() && "rotate-90")} />
          <span data-group-summary class="truncate text-xs text-muted-foreground">{summary()}</span>
        </button>
        <Show when={running()}>
          {(v) => (
            <span data-group-running class="inline-flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
              <IsoLoader data-group-spinner size={14} />
              <span class="font-mono">{v().tool}</span>
            </span>
          )}
        </Show>
        <Show when={failed() > 0}>
          <span data-group-failed class="shrink-0 rounded-md bg-danger/15 px-1.5 py-0.5 text-xs text-danger">{failed()} failed</span>
        </Show>
      </div>
      <For each={failedViews()}>{(view) => <div class="px-3 pb-3"><ToolErrorCard view={view} /></div>}</For>
      <div class={cn("grid transition-[grid-template-rows] duration-150", open() ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
        <div class="min-h-0 overflow-hidden" aria-hidden={!open()}>
          <div class="space-y-2 border-t border-hairline p-3">
            <For each={ids()}>{(id) => <Show when={partFor(id)}>{(part) => <PartRow part={part()} streaming={props.streaming} />}</Show>}</For>
          </div>
        </div>
      </div>
    </div>
  );
}
