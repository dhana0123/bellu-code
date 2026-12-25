import type { Part } from "@bellucode/client";
import { cn, CubeLoader } from "@bellucode/ui";
import { ChevronRight } from "lucide-solid";
import { createSignal, Show } from "solid-js";
import { elapsedLabel } from "../logic/duration";
import { useFollowAnchor } from "../follow-context";
import { useExpansion } from "../logic/expansion";
import { timelineSettings } from "../logic/timeline-settings";
import { reasoningSummary } from "../logic/reasoning-summary";
import { MarkdownView } from "../markdown-view";
import { describePart } from "../parts";

const num = (v: unknown): number | undefined => (typeof v === "number" && Number.isFinite(v) ? v : undefined);
/**
 * Header state of a reasoning part: streaming until its data carries `time_end`. While streaming the label is
 * "Thinking…"; when done it is the bold title of the text or "Thought", with the duration shown separately.
 */
export function thoughtState(
  part: Part,
  streaming?: boolean,
): { text: string; body: string; done: boolean; label: string; duration?: string; redacted: boolean } {
  const view = describePart(part);
  const text = view.kind === "reasoning" ? view.text : "";
  const d = part.data && typeof part.data === "object" ? (part.data as Record<string, unknown>) : {};
  // A redacted block has no readable text and is stored closed.
  if (d.redacted === true) return { text: "", body: "", done: true, label: "Redacted thinking", redacted: true };
  const { title, body } = reasoningSummary(text);
  const end = num(d.time_end);
  // In progress: spinner and no elapsed time. Old stored parts have no time_end; once the message is complete they are done.
  if (end === undefined && streaming !== false) return { text, body, done: false, label: "Thinking…", redacted: false };
  const label = title ?? "Thought";
  if (end === undefined) return { text, body, done: true, label, redacted: false };
  const start = num(d.time_start) ?? end - (part.time_updated - part.time_created);
  return { text, body, done: true, label, duration: start <= end ? elapsedLabel(start, end) : undefined, redacted: false };
}
/**
 * Disclosure for a reasoning part. It opens or closes on mount from the user's earlier choice for this part in the
 * session view's expansion memory, else from the Thinking setting (`show` opens). Later settings changes
 * apply only to blocks that mount after them. The signal lives in the component, so it survives streaming updates.
 */
export function ThoughtBlock(props: { part: Part; streaming?: boolean }) {
  const memory = useExpansion();
  const anchor = useFollowAnchor();
  const [open, setOpenSignal] = createSignal(memory?.get(props.part.id) ?? timelineSettings().thinking === "show");
  const setOpen = (value: boolean) => {
    setOpenSignal(value);
    memory?.set(props.part.id, value);
  };
  const state = () => thoughtState(props.part, props.streaming);
  return (
    <Show when={state().redacted || !state().done || state().text !== ""}>
      <div
        data-part="reasoning"
        data-redacted={state().redacted ? "" : undefined}
        data-state={open() ? "open" : "closed"}
        class="rounded-lg border border-hairline bg-layer-1 text-foreground"
      >
        <button
          type="button"
          aria-expanded={state().redacted ? undefined : open()}
          disabled={state().redacted}
          onClick={(e) => {
            const toggle = () => setOpen(!open());
            if (anchor) anchor(e.currentTarget as HTMLElement, toggle);
            else toggle();
          }}
          class="flex w-full min-w-0 items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Show when={!state().redacted}>
            <ChevronRight class={cn("size-4 shrink-0 transition-transform duration-150", open() && "rotate-90")} />
          </Show>
          <span data-thought-label class={cn("text-xs text-muted-foreground", !state().done && "text-shimmer")}>{state().label}</span>
          <Show when={state().duration}>
            <span data-thought-duration class="text-xs text-muted-foreground">{state().duration}</span>
          </Show>
          <Show when={!state().done}>
            <CubeLoader data-thought-spinner size={14} />
          </Show>
        </button>
        <Show when={!state().redacted}>
          <div class={cn("grid transition-[grid-template-rows] duration-150", open() ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
            <div class="min-h-0 overflow-hidden" aria-hidden={!open()}>
              <div class="border-t border-hairline p-3">
                <MarkdownView text={state().body} streaming={props.streaming} class="text-muted-foreground" />
              </div>
            </div>
          </div>
        </Show>
      </div>
    </Show>
  );
}
