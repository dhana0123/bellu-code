import type { BelluClient } from "../events/provider";
import { worktreeBranch } from "./logic/branch";
import type { Selection } from "./logic/selection";

export interface StartResult {
  /** The session that was created. */
  session: { id: string };
  /** Set when a step after the session was created failed; the prompt was not sent. */
  error?: unknown;
}

/**
 * Starts a session where the selection says: creates the session in the project, applies the target (a new
 * worktree or an existing worktree folder), then calls `send` with the session id. A failure of
 * `session.create` rejects. A failure after that resolves with the session and the error so the caller can
 * open the session and offer the prompt again.
 */
export async function startSession(
  client: BelluClient,
  selection: Selection,
  send: (sessionId: string) => Promise<void>,
): Promise<StartResult> {
  const projectId = selection.projectId;
  const session = await client.session.create(projectId ? { project_id: projectId } : {});
  try {
    const target = selection.target;
    if (target.kind === "new-worktree") {
      await client.worktree.create({
        branch: worktreeBranch(session.id),
        session_id: session.id,
        ...(projectId ? { project_id: projectId } : {}),
      });
    } else if (target.kind === "worktree") {
      await client.session.directory(session.id, { directory: target.directory });
    }
    await send(session.id);
  } catch (error) {
    return { session, error };
  }
  return { session };
}
