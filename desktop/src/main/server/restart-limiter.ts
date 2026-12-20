/** Backoff before each restart attempt, in milliseconds. */
export const BACKOFF_MS = [250, 500, 1000] as const

export const MAX_RESTARTS = 3
export const WINDOW_MS = 60_000

/**
 * Decides whether an unexpected server exit may be followed by a restart.
 * More than MAX_RESTARTS exits within WINDOW_MS means the server is failing.
 */
export class RestartLimiter {
  private exits: number[] = []

  /** Records an exit at `now`. Returns the backoff to wait, or null when the limit is exceeded. */
  record(now: number): number | null {
    this.exits = this.exits.filter((t) => now - t < WINDOW_MS)
    this.exits.push(now)
    if (this.exits.length > MAX_RESTARTS) return null
    return BACKOFF_MS[this.exits.length - 1] ?? BACKOFF_MS[BACKOFF_MS.length - 1]!
  }
}
