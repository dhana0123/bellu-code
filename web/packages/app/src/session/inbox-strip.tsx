import type { InboxItem } from "@bellucode/client";
import { ArrowLeftRight, X } from "lucide-solid";
import { createEffect, createSignal, For, on, onCleanup, Show, type Accessor } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { describeError } from "../shell/errors";
import { applyInboxEvent, deliveryLabel, otherDelivery, pendingFor, previewText, removeItem, upsertItem } from "./logic/inbox";

/**
 * Pending inbox items of the current session: loaded from `inbox.list`, kept current by the
 * `inbox.*` events and reloaded after a resync or a session change.
 */
export function createSessionInbox(sessionId: Accessor<string>) {
  const client = useClient();
  const events = useEvents();
  const [items, setItems] = createSignal<readonly InboxItem[]>([]);

  const load = async (id: string) => {
    try {
      const list = await client.inbox.list(id);
      if (id === sessionId()) setItems(pendingFor(list.data ?? [], id));
    } catch {
      // The strip is extra information; keep what is shown and wait for events.
    }
  };

  const off = events.listen((event) => {
    if (event.type === "server.resync") void load(sessionId());
    else setItems((cur) => applyInboxEvent(cur, sessionId(), event));
  });
  onCleanup(off);
  createEffect(
    on(sessionId, (id) => {
      setItems([]);
      void load(id);
    }),
  );

  return {
    items,
    put: (item: InboxItem) => setItems((cur) => upsertItem(cur, item)),
    drop: (id: string) => setItems((cur) => removeItem(cur, id)),
  };
}

export type SessionInbox = ReturnType<typeof createSessionInbox>;

/** Prompts waiting for the running turn: preview, mode chip, switch between steer and queue, cancel. */
export function InboxStrip(props: { sessionId: string; inbox: SessionInbox }) {
  const client = useClient();
  const [error, setError] = createSignal<string | null>(null);
  const [working, setWorking] = createSignal<string | null>(null);

  const run = async (id: string, action: () => Promise<void>) => {
    if (working()) return;
    setWorking(id);
    try {
      await action();
      setError(null);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setWorking(null);
    }
  };
  const toggle = (item: InboxItem) =>
    run(item.id, async () => {
      props.inbox.put(await client.inbox.update(props.sessionId, item.id, { delivery: otherDelivery(item.delivery) }));
    });
  const cancel = (item: InboxItem) =>
    run(item.id, async () => {
      await client.inbox.cancel(props.sessionId, item.id);
      props.inbox.drop(item.id);
    });

  return (
    <Show when={props.inbox.items().length > 0}>
      <div data-component="inbox-strip" aria-label="Waiting prompts" class="flex flex-col gap-0.5 rounded-lg border border-hairline bg-layer-1 p-1">
        <For each={props.inbox.items()}>
          {(item) => (
            <div data-inbox-item={item.id} data-delivery={item.delivery} class="flex h-7 min-w-0 items-center gap-2 rounded-md px-2">
              <span class="min-w-0 flex-1 truncate text-[13px] leading-5 text-foreground">{previewText(item)}</span>
              <span
                data-delivery-chip
                title={item.delivery === "queue" ? "Starts after the current turn completes" : "Joins the running turn at its next step"}
                class="inline-flex h-5 shrink-0 items-center rounded-full border border-hairline px-2 text-[11px] leading-4 text-muted-foreground"
              >
                {deliveryLabel(item.delivery)}
              </span>
              <button
                type="button"
                aria-label={item.delivery === "queue" ? "Switch to steer" : "Switch to queue"}
                disabled={working() !== null}
                onClick={() => void toggle(item)}
                class="inline-flex size-6 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50"
              >
                <ArrowLeftRight size={13} />
              </button>
              <button
                type="button"
                aria-label="Cancel"
                disabled={working() !== null}
                onClick={() => void cancel(item)}
                class="inline-flex size-6 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50"
              >
                <X size={13} />
              </button>
            </div>
          )}
        </For>
        <Show when={error()}>
          {(message) => <p role="alert" data-inbox-error class="px-2 text-[12px] leading-4 text-danger">{message()}</p>}
        </Show>
      </div>
    </Show>
  );
}
