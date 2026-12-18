import type { BackgroundChild } from "@bellucode/client";
import { Loader2 } from "lucide-solid";
import { createEffect, createSignal, For, on, onCleanup, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { applyBackgroundEvent, backgroundLabel } from "./logic/background";

/** A pill listing the subagents this session runs in the background, each linking to its session. */
export function BackgroundIndicator(props: { sessionId: string }) {
  const client = useClient();
  const events = useEvents();
  const [children, setChildren] = createSignal<readonly BackgroundChild[]>([]);

  const load = async (id: string) => {
    try {
      const res = await client.session.background(id);
      if (id === props.sessionId) setChildren(res.data ?? []);
    } catch {
      // Keep what is shown and follow the events.
    }
  };
  const off = events.listen((event) => {
    if (event.type === "server.resync") void load(props.sessionId);
    else setChildren((cur) => applyBackgroundEvent(cur, props.sessionId, event));
  });
  onCleanup(off);
  createEffect(
    on(
      () => props.sessionId,
      (id) => {
        setChildren([]);
        void load(id);
      },
    ),
  );

  return (
    <Show when={children().length > 0}>
      <div
        role="status"
        data-component="background-indicator"
        class="flex min-w-0 items-center gap-2 self-start rounded-full border border-hairline bg-layer-1 px-3 py-1 text-[12px] leading-4 text-muted-foreground"
      >
        <Loader2 size={12} class="shrink-0 animate-spin text-icon-muted" />
        <span class="shrink-0">{backgroundLabel(children().length)}</span>
        <For each={children()}>
          {(c) => (
            <a href={`/session/${c.session_id}`} data-background-child={c.session_id} class="truncate text-foreground hover:underline">
              @{c.agent}
            </a>
          )}
        </For>
      </div>
    </Show>
  );
}
