import type { Part } from "@bellucode/client";
import { cn, IsoLoader } from "@bellucode/ui";
import { ChevronRight } from "lucide-solid";
import { createMemo, createSignal, For, Show } from "solid-js";
import { useFollowAnchor } from "../follow-context";
import { useExpansion } from "../logic/expansion";
import { timelineSettings } from "../logic/timeline-settings";
import { explorationLabel, failedCount } from "../logic/tool-summary";
import { PartRow } from "../part-row";
import { describePart } from "../parts";
import type { ToolView } from "./registry";
const toolView = (part: Part): ToolView | undefined => {
  const view = describePart(part);
  return view.kind === "tool" ? view : undefined;
};
/** Key of a group's open state in the expansion memory: the group is keyed by its first part. */
const memoryKey = (parts: readonly Part[]) => `group:${parts[0]?.id ?? ""}`;
/**
 * Exploration group: a run of adjacent read, search and fetch tools under one `explorationLabel` header. It opens by
 * default at High verbosity, and the user's choice is remembered per session view. Pinned parts (awaiting permission,
 * open question) stay visible below the header while the group is closed. Children render through `PartRow` keyed by
 * part id, so neither this group nor its children lose state when parts update while a tool runs.
 */
export function ToolGroup(props: { parts: readonly Part[]; pinned?: readonly Part[]; streaming?: boolean }) {
  const memory = useExpansion();
  const anchor = useFollowAnchor();
  const [open, setOpenSignal] = createSignal(memory?.get(memoryKey(props.parts)) ?? timelineSettings().verbosity === "high");
  const setOpen = (value: boolean) => {
    setOpenSignal(value);
    memory?.set(memoryKey(props.parts), value);
  };
  const views = createMemo(() => props.parts.map(toolView).filter((v): v is ToolView => v !== undefined));
  const label = () => explorationLabel(views());
  const failed = () => failedCount(views());
  const running = () => views().find((v) => v.status === "running");
  const isFailed = (p: Part) => toolView(p)?.status === "error";
  const failedIds = createMemo(() => props.parts.filter(isFailed).map((p) => p.id));
  const ids = createMemo(() => props.parts.filter((p) => !isFailed(p)).map((p) => p.id));
  const partFor = (id: string) => props.parts.find((p) => p.id === id);
  // Failed tools already show a collapsed danger row above, so only the other pinned parts appear below the header.
  const pinnedIds = createMemo(() => (props.pinned ?? []).filter((p) => !isFailed(p)).map((p) => p.id));
  const pinnedFor = (id: string) => props.pinned?.find((p) => p.id === id);
  return (
    <div data-part="tool-group" data-tool-group data-state={open() ? "open" : "closed"} class="rounded-lg border border-hairline bg-layer-1 text-foreground">
      <div class="flex items-center gap-2 pe-3">
        <button
          type="button"
          aria-expanded={open()}
          onClick={(e) => {
            const toggle = () => setOpen(!open());
            if (anchor) anchor(e.currentTarget as HTMLElement, toggle);
            else toggle();
          }}
          class="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ChevronRight class={cn("size-4 shrink-0 transition-transform duration-150", open() && "rotate-90")} />
          <span data-group-summary class="truncate text-xs text-muted-foreground">{label()}</span>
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
      <Show when={failedIds().length > 0}>
        <div data-group-failed-rows class="space-y-2 px-3 pb-3">
          <For each={failedIds()}>{(id) => <Show when={partFor(id)}>{(part) => <PartRow part={part()} streaming={props.streaming} />}</Show>}</For>
        </div>
      </Show>
      <Show when={!open() && pinnedIds().length > 0}>
        <div data-group-pinned class="space-y-2 px-3 pb-3">
          <For each={pinnedIds()}>{(id) => <Show when={pinnedFor(id)}>{(part) => <PartRow part={part()} streaming={props.streaming} />}</Show>}</For>
        </div>
      </Show>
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
