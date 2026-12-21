import type { ScanStreamEvent } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { ArrowDown } from "lucide-solid";
import { For, Show, createEffect, createSignal, on, onMount } from "solid-js";

/** The text of one stream event for the log. */
export const eventText = (e: { kind: string; engine?: string; file?: string; status?: string; reason?: string; message?: string }) =>
  [e.kind, e.engine, e.status, e.file, e.reason, e.message].filter(Boolean).join(" ");

/** Distance (px) from the bottom within which the log counts as scrolled to the end. */
const PIN_SLACK = 24;

/**
 * The scan event log. It follows new lines to the bottom while the reader is at the bottom; scrolling up stops the
 * follow and shows a button that jumps back to the newest line.
 */
export function LogView(props: { events: readonly ScanStreamEvent[]; class?: string }) {
  let list: HTMLOListElement | undefined;
  const [pinned, setPinned] = createSignal(true);
  const toEnd = () => {
    if (list) list.scrollTop = list.scrollHeight;
  };
  onMount(toEnd);
  createEffect(
    on(
      () => props.events.length,
      () => {
        if (pinned()) toEnd();
      },
      { defer: true },
    ),
  );
  return (
    <div class={cn("relative flex min-h-0 flex-col", props.class)}>
      <ol
        ref={list}
        role="log"
        aria-label="Scan events"
        aria-live="off"
        onScroll={() => {
          if (list) setPinned(list.scrollHeight - list.scrollTop - list.clientHeight <= PIN_SLACK);
        }}
        class="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto rounded-md border border-hairline bg-layer-1 px-2 py-1.5 font-mono text-[11px] text-muted-foreground"
      >
        <For each={props.events}>
          {(event) => (
            <li class="whitespace-pre-wrap break-all" title={eventText(event)}>
              {eventText(event)}
            </li>
          )}
        </For>
      </ol>
      <Show when={!pinned()}>
        <button
          type="button"
          aria-label="Scroll to the latest line"
          onClick={() => {
            setPinned(true);
            toEnd();
          }}
          class="absolute bottom-2 right-3 inline-flex h-6 items-center gap-1 rounded-full border border-hairline-strong bg-background px-2 text-[11px] text-foreground shadow-sm hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ArrowDown size={11} /> Latest
        </button>
      </Show>
    </div>
  );
}
