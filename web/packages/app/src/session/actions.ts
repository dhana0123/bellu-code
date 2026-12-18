import type { BelluClient } from "../events/provider";
import type { Message, Part, SessionInfo } from "@bellucode/client";

export const MAX_TITLE = 256;

/** Returns an error message for a rename title the server would reject, or null. */
export function renameProblem(title: string): string | null {
  const t = title.trim();
  if (t.length === 0) return "Title cannot be empty";
  return t.length > MAX_TITLE ? `Title must be at most ${MAX_TITLE} characters` : null;
}

/** The newest user message: the point a "revert" returns the session to. */
export function lastUserMessage(messages: readonly Message[]): Message | undefined {
  let found: Message | undefined;
  for (const m of messages) if (m.role === "user" && (!found || m.seq > found.seq)) found = m;
  return found;
}

/**
 * The user message that started the turn of `message`: the same turn id when both have one,
 * else the newest user message before it. Undo on an assistant reply returns the session to this point.
 */
export function turnStart(messages: readonly Message[], message: Message): Message | undefined {
  if (message.role === "user") return message;
  if (message.turn_id) {
    const same = messages.find((m) => m.role === "user" && m.turn_id === message.turn_id);
    if (same) return same;
  }
  let found: Message | undefined;
  for (const m of messages) if (m.role === "user" && m.seq < message.seq && (!found || m.seq > found.seq)) found = m;
  return found;
}

/** The text a user message was sent with, from its text parts. */
export function messageText(parts: readonly Part[] | undefined): string {
  return (parts ?? [])
    .filter((p) => p.type === "text")
    .map((p) => {
      const text = (p.data as { text?: unknown } | null)?.text;
      return typeof text === "string" ? text : "";
    })
    .join("\n")
    .trim();
}

/** Session actions over the API client. The server emits the matching events; the screens apply them. */
export function createSessionActions(client: BelluClient) {
  return {
    rename: (id: string, title: string): Promise<SessionInfo> => {
      const problem = renameProblem(title);
      return problem ? Promise.reject(new Error(problem)) : client.session.update(id, { title: title.trim() });
    },
    /** Forks the session; a message id copies only the history before it. */
    fork: (id: string, messageId?: string): Promise<SessionInfo> =>
      client.session.fork(id, messageId ? { message_id: messageId } : {}),
    revert: (id: string, messageId: string): Promise<SessionInfo> => client.session.revert(id, { message_id: messageId }),
    /** Brings back the messages and files of a staged revert. */
    unrevert: (id: string): Promise<SessionInfo> => client.session.unrevert(id),
    remove: (id: string): Promise<void> => client.session.delete(id),
  };
}
export type SessionActions = ReturnType<typeof createSessionActions>;
