import type { StatusItem } from "@bellucode/client";
import { type Accessor, createEffect, createSignal, on, onCleanup } from "solid-js";
import type { BelluClient } from "../events/provider";

/**
 * Plugin status items for the composer footer (GET /api/session/{id}/composer-status).
 * Reloads when the session changes, when its folder changes and when the session becomes idle.
 * A missing or failing call leaves no items.
 */
export function createComposerStatus(
  client: BelluClient,
  events: { listen: (listener: (event: { type: string; data?: unknown }) => void) => () => void },
  sessionId: Accessor<string>,
  directory: Accessor<string | undefined>,
) {
  const [items, setItems] = createSignal<readonly StatusItem[]>([]);
  let seq = 0;
  const load = () => {
    const id = sessionId();
    const mine = ++seq;
    Promise.resolve()
      .then(() => client.composer.status(id))
      .then(
        (res) => mine === seq && setItems(res.items ?? []),
        () => mine === seq && setItems([]),
      );
  };
  createEffect(on([sessionId, directory], load));
  const off = events.listen((e) => {
    const sid = (e.data as { session_id?: string } | undefined)?.session_id;
    if (e.type === "session.idle" && sid === sessionId()) load();
  });
  onCleanup(off);
  return items;
}
