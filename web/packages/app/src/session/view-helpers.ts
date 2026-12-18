export const FOLLOW_THRESHOLD = 80
export const MIN_LINES = 1
export const MAX_LINES = 8

export function shouldFollow(m: { scrollTop: number; clientHeight: number; scrollHeight: number }): boolean {
  return m.scrollHeight - m.scrollTop - m.clientHeight <= FOLLOW_THRESHOLD
}

/** Number of lines in text, clamped to 1..8. */
export function clampLines(text: string): number {
  const n = text.split("\n").length
  return Math.min(MAX_LINES, Math.max(MIN_LINES, n))
}
