import type { BelluClient } from "../events/provider";
import type { Message, SessionInfo } from "@bellucode/client";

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
    remove: (id: string): Promise<void> => client.session.delete(id),
  };
}
export type SessionActions = ReturnType<typeof createSessionActions>;
