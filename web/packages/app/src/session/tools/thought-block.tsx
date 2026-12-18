import type { Part } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { ChevronRight, Loader2 } from "lucide-solid";
import { createSignal, Show } from "solid-js";
import { formatDuration } from "../logic/duration";
import { MarkdownView } from "../markdown-view";
import { describePart } from "../parts";

const num = (v: unknown): number | undefined => (typeof v === "number" && Number.isFinite(v) ? v : undefined);

/** Header label and state of a reasoning part: streaming until its data carries `time_end`. */
export function thoughtState(part: Part, streaming?: boolean): { text: string; done: boolean; label: string } {
  const view = describePart(part);
  const text = view.kind === "reasoning" ? view.text : "";
  const d = part.data && typeof part.data === "object" ? (part.data as Record<string, unknown>) : {};
  const end = num(d.time_end);
  // Old stored parts have no time_end; once the message is complete they are done.
  if (end === undefined && streaming === false) return { text, done: true, label: "Thought" };
  if (end === undefined) return { text, done: false, label: "Thinking…" };
  const start = num(d.time_start);
  const ms = start !== undefined ? end - start : part.time_updated - part.time_created;
  const dur = formatDuration(ms);
  return { text, done: true, label: dur ? `Thought ${dur}` : "Thought" };
}

/** Collapsed disclosure for a reasoning part. The expansion signal lives in the component, so it survives streaming updates. */
export function ThoughtBlock(props: { part: Part; streaming?: boolean }) {
  const [open, setOpen] = createSignal(false);
  const state = () => thoughtState(props.part, props.streaming);
  return (
    <Show when={!state().done || state().text !== ""}>
      <div data-part="reasoning" data-state={open() ? "open" : "closed"} class="rounded-lg border border-hairline bg-layer-1 text-foreground">
        <button
          type="button"
          aria-expanded={open()}
          onClick={() => setOpen(!open())}
          class="flex w-full min-w-0 items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ChevronRight class={cn("size-4 shrink-0 transition-transform duration-150", open() && "rotate-90")} />
          <span data-thought-label class="text-xs text-muted-foreground">{state().label}</span>
          <Show when={!state().done}>
            <Loader2 data-thought-spinner aria-hidden="true" class="size-3.5 shrink-0 animate-spin text-muted-foreground" />
          </Show>
        </button>
        <div class={cn("grid transition-[grid-template-rows] duration-150", open() ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
          <div class="min-h-0 overflow-hidden" aria-hidden={!open()}>
            <div class="border-t border-hairline p-3">
              <MarkdownView text={state().text} class="text-muted-foreground" />
            </div>
          </div>
        </div>
      </div>
    </Show>
  );
}
