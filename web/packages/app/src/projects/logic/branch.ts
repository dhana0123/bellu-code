/** Branch name for a session's new worktree: `bellu/` plus the last 8 letters or digits of the id. */
export function worktreeBranch(sessionId: string): string {
  const tail = sessionId.toLowerCase().replace(/[^a-z0-9]/g, "").slice(-8);
  return `bellu/${tail === "" ? "session" : tail}`;
}
