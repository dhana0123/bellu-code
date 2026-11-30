export const MAX_PACKETS = 40

export type Packet = {
  /** Index into the caller's link list. */
  link: number
  /** Start position along the link, in [0, 1). Strictly increasing with packet index. */
  offset: number
  /** True when the packet travels target to source. Alternates by packet index. */
  reverse: boolean
  /** Seconds for one full trip. Ignored for static placement. */
  duration: number
  /** Index into the renderer's packet color list. */
  tint: number
}

/**
 * Builds up to MAX_PACKETS packet descriptors for `links` links (a count, or a
 * list whose length is used). Links are sampled evenly when there are more than
 * MAX_PACKETS. `reducedMotion` does not change the offsets: the renderer places
 * static packets at `offset` instead of animating them.
 */
export function buildPackets(links: number | readonly unknown[], reducedMotion = false): Packet[] {
  const total = typeof links === "number" ? links : links.length
  const linkCount = Number.isFinite(total) ? Math.max(0, Math.floor(total)) : 0
  const count = Math.min(linkCount, MAX_PACKETS)
  void reducedMotion
  return Array.from({ length: count }, (_, i) => ({
    link: Math.floor((i * linkCount) / count),
    offset: i / count,
    reverse: i % 2 === 1,
    duration: 4 + (i % 5) * 0.9,
    tint: i % 4,
  }))
}
