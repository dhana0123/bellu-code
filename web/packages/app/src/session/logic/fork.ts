import type { Message } from "@bellucode/client";

/**
 * The `message_id` to send to `session.fork` for "Fork from here" on `message`.
 * The server copies the history strictly before the given message, so the id
 * is that of the next message in `seq` order. Undefined when `message` is the
 * last one (the server then copies every settled message) or is not listed.
 */
export function forkMessageId(messages: readonly Message[], message: Message): string | undefined {
  const sorted = [...messages].sort((a, b) => a.seq - b.seq);
  const at = sorted.findIndex((m) => m.id === message.id);
  return at < 0 ? undefined : sorted[at + 1]?.id;
}
