/** Pure windowing helpers for long timelines. No DOM access. */

export interface TurnLayout {
  key: string;
  /** Measured height in px. Undefined when the turn has never been measured. */
  height?: number;
}

export interface TurnWindow {
  /** Keys of turns that must render their full content. */
  mounted: Set<string>;
  /**
   * Height in px for every turn that is NOT mounted (render it as a spacer of
   * this height). Unmounted turns always have a cached height, so the value is
   * never a guess.
   */
  spacer: Map<string, number>;
}

/**
 * Decides which turns to mount.
 *
 * Offsets accumulate from cached heights; a turn without a cached height counts
 * as 0 for offset purposes and is always mounted. A turn is mounted when its
 * range intersects [scrollTop - overscan, scrollTop + viewport + overscan]. The
 * last turn is always mounted.
 */
export function visibleTurns(
  layouts: readonly TurnLayout[],
  scrollTop: number,
  viewport: number,
  overscan: number,
): TurnWindow {
  const mounted = new Set<string>();
  const spacer = new Map<string, number>();
  const lo = scrollTop - overscan;
  const hi = scrollTop + viewport + overscan;
  let offset = 0;
  layouts.forEach((layout, i) => {
    const height = layout.height;
    const last = i === layouts.length - 1;
    if (height === undefined || last) {
      mounted.add(layout.key);
      offset += height ?? 0;
      return;
    }
    const end = offset + height;
    if (end >= lo && offset <= hi) mounted.add(layout.key);
    else spacer.set(layout.key, height);
    offset = end;
  });
  return { mounted, spacer };
}

export interface HeightCache {
  get(sessionId: string, key: string): number | undefined;
  set(sessionId: string, key: string, h: number): void;
  clear(sessionId: string): void;
}

/** Per-session cache of measured turn heights. Sessions never share entries. */
export function createHeightCache(): HeightCache {
  const sessions = new Map<string, Map<string, number>>();
  return {
    get: (sessionId, key) => sessions.get(sessionId)?.get(key),
    set(sessionId, key, h) {
      let m = sessions.get(sessionId);
      if (!m) sessions.set(sessionId, (m = new Map()));
      m.set(key, h);
    },
    clear: (sessionId) => void sessions.delete(sessionId),
  };
}
