import type { Part } from "@bellucode/client";
import { cn, IsoLoader } from "@bellucode/ui";
import { ChevronRight } from "lucide-solid";
import { createMemo, createSignal, For, type JSX, Show } from "solid-js";
import { summarizeActivity } from "../logic/activity-summary";
import { useFollowAnchor } from "../follow-context";
import { useExpansion } from "../logic/expansion";
import type { Row } from "../logic/rows";
import { PartRow } from "../part-row";
type ActivityRowData = Extract<Row, { kind: "activity" }>;
/** Key of the row's open state in the expansion memory: the row is keyed by its first part. */
const memoryKey = (row: ActivityRowData) => `activity:${row.parts[0]?.id ?? ""}`;
/**
 * Low verbosity: one card wrapping a run of tools, thoughts and notices under a count label such as
 * "2 commands, 1 thought". Closed by default; the user's choice is remembered per session view. While closed, pinned
 * parts (awaiting permission, errors) stay visible below the header. Children render through `renderRows`, which the
 * Timeline supplies so nested exploration groups and thoughts use their own components without a circular import.
 */
export function ActivityRow(props: {
  row: ActivityRowData;
  streaming?: boolean;
  renderRows: (rows: Row[], streaming?: boolean) => JSX.Element;
}) {
  const memory = useExpansion();
  const anchor = useFollowAnchor();
  const [open, setOpenSignal] = createSignal(memory?.get(memoryKey(props.row)) ?? false);
  const setOpen = (value: boolean) => {
    setOpenSignal(value);
    memory?.set(memoryKey(props.row), value);
  };
  const summary = createMemo(() => summarizeActivity(props.row, props.streaming === true));
  const pinnedIds = createMemo(() => props.row.pinned.map((p) => p.id));
  const pinnedFor = (id: string): Part | undefined => props.row.pinned.find((p) => p.id === id);
  return (
    <div data-part="activity" data-activity-row data-state={open() ? "open" : "closed"} class="rounded-lg border border-hairline bg-layer-1 text-foreground">
      <button
        type="button"
        aria-expanded={open()}
        onClick={(e) => {
            const toggle = () => setOpen(!open());
            if (anchor) anchor(e.currentTarget as HTMLElement, toggle);
            else toggle();
          }}
        class="flex w-full min-w-0 items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <ChevronRight class={cn("size-4 shrink-0 transition-transform duration-150", open() && "rotate-90")} />
        <span data-activity-summary class={cn("truncate text-xs text-muted-foreground", summary().active && "text-shimmer")}>{summary().label}</span>
        <Show when={summary().active && !open()}>
          <IsoLoader data-activity-spinner size={14} />
        </Show>
      </button>
      <Show when={!open() && pinnedIds().length > 0}>
        <div data-activity-pinned class="space-y-2 px-3 pb-3">
          <For each={pinnedIds()}>{(id) => <Show when={pinnedFor(id)}>{(part) => <PartRow part={part()} streaming={props.streaming} />}</Show>}</For>
        </div>
      </Show>
      <div class={cn("grid transition-[grid-template-rows] duration-150", open() ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
        <div class="min-h-0 overflow-hidden" aria-hidden={!open()}>
          <div class="space-y-2 border-t border-hairline p-3">{props.renderRows(props.row.children, props.streaming)}</div>
        </div>
      </div>
    </div>
  );
}
