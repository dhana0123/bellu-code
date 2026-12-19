import type { InboxItem } from "@bellucode/client";
import { createEffect, createSignal, on, onCleanup, type Accessor } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { applyInboxEvent, pendingFor, removeItem, upsertItem } from "./logic/inbox";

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
