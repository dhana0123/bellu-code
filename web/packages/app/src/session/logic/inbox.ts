import type { Event, InboxItem } from "@bellucode/client";

export type Delivery = "steer" | "queue";

/** The other delivery mode, for the switch action. */
export function otherDelivery(d: string): Delivery {
  return d === "queue" ? "steer" : "queue";
}

/** Short label for the mode chip. */
export function deliveryLabel(d: string): string {
  return d === "queue" ? "Queued" : "Steer";
}

/** Pending items of one session in delivery order (seq). */
export function pendingFor(items: readonly InboxItem[], sessionId: string): InboxItem[] {
  return items.filter((i) => i.session_id === sessionId && i.status === "pending").sort((a, b) => a.seq - b.seq);
}

/** Puts an item into the list, replacing an item with the same id; only pending items are kept. */
export function upsertItem(items: readonly InboxItem[], item: InboxItem): InboxItem[] {
  const rest = items.filter((i) => i.id !== item.id);
  return item.status === "pending" ? pendingFor([...rest, item], item.session_id) : rest;
}

/** Drops an item by id. */
export function removeItem(items: readonly InboxItem[], id: string): InboxItem[] {
  return items.filter((i) => i.id !== id);
}

/**
 * Applies an inbox event to the pending items of one session. Events of other sessions and other
 * types return the list unchanged (same reference).
 */
export function applyInboxEvent(items: readonly InboxItem[], sessionId: string, event: Event): readonly InboxItem[] {
  switch (event.type) {
    case "inbox.added":
    case "inbox.changed":
      return event.data.item.session_id === sessionId ? upsertItem(items, event.data.item) : items;
    case "inbox.delivered":
    case "inbox.removed":
      return event.data.item.session_id === sessionId ? removeItem(items, event.data.item.id) : items;
    default:
      return items;
  }
}

/** One-line preview of an item: the first non-empty line, cut to `max` characters. */
export function previewText(item: Pick<InboxItem, "kind" | "text">, max = 80): string {
  if (item.kind === "compact") return "Compact the conversation";
  const line = (item.text ?? "").split("\n").map((l) => l.trim()).find((l) => l.length > 0) ?? "";
  return line.length > max ? `${line.slice(0, max - 1).trimEnd()}…` : line;
}

/** Items wait without a running turn: a stop or failure parked them until resume or new input. */
export function queueParked(items: readonly InboxItem[], busy: boolean): boolean {
  return !busy && items.length > 0;
}

/**
 * The `delivery` to send with a prompt. While idle nothing is sent (the prompt starts a turn). While
 * busy, a queue request (Mod+Enter or the queue mode) sends "queue"; otherwise nothing, so the server
 * default (steer) applies.
 */
export function deliveryFor(busy: boolean, queue: boolean): Delivery | undefined {
  return busy && queue ? "queue" : undefined;
}
