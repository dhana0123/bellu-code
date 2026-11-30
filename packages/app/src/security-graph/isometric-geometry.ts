export type IsoPoint = readonly [number, number]

export type CubeFaces = {
  top: readonly IsoPoint[]
  left: readonly IsoPoint[]
  right: readonly IsoPoint[]
}

export type BackgroundCell = {
  x: number
  y: number
  /** Number of cubes stacked in this cell (1 or 2). */
  height: number
  /** Painter's-order key: smaller values are drawn first. */
  depth: number
}

/** cos(30 degrees). Face edges run at 30 degrees from the horizontal. */
export const ISO_COS = Math.cos(Math.PI / 6)
export const ISO_SLOPE = Math.tan(Math.PI / 6)

/** (x, y) is the front corner of the top face; the body hangs below it. */
export function cubeFaces(x: number, y: number, size: number): CubeFaces {
  const h = size * ISO_COS
  const half = size / 2
  return {
    top: [
      [x, y - size],
      [x + h, y - half],
      [x, y],
      [x - h, y - half],
    ],
    left: [
      [x - h, y - half],
      [x, y],
      [x, y + size],
      [x - h, y + half],
    ],
    right: [
      [x, y],
      [x + h, y - half],
      [x + h, y + half],
      [x, y + size],
    ],
  }
}

/** Formats a polygon for an SVG `points` attribute. */
export function facePoints(points: readonly IsoPoint[]): string {
  return points.map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`).join(" ")
}

/** Label text drawn on the cube tag. */
export function cubeLabel(name: string): string {
  return name.toUpperCase()
}

/** Accessible name for a cube: the node name and its (localized) kind. */
export function cubeAccessibleName(name: string, kindLabel: string): string {
  return `${name}, ${kindLabel}`
}

const BACKGROUND_SEED = 11
const BACKGROUND_SIZE = 92
const BACKGROUND_WIDTH = 1200
const BACKGROUND_HEIGHT = 440

function seededRandom(seed: number) {
  let state = seed
  return () => {
    state = (state + 0x6d2b79f5) | 0
    let t = Math.imul(state ^ (state >>> 15), 1 | state)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

/** Scattered low cubes, one or two high, from a constant seed so every call returns the same field. */
export function backgroundCells(): BackgroundCell[] {
  const random = seededRandom(BACKGROUND_SEED)
  const size = BACKGROUND_SIZE
  const cells: BackgroundCell[] = []
  for (let gx = -8; gx <= 16; gx++) {
    for (let gy = -8; gy <= 16; gy++) {
      const x = BACKGROUND_WIDTH / 2 + (gx - gy) * size * ISO_COS
      const y = 40 + (gx + gy) * size * 0.5
      if (x < -size || x > BACKGROUND_WIDTH + size || y < -size || y > BACKGROUND_HEIGHT + size * 1.6) continue
      const r = random()
      if (r > 0.42) continue
      cells.push({ x, y, height: r < 0.12 ? 2 : 1, depth: gx + gy })
    }
  }
  return cells.sort((a, b) => a.depth - b.depth || a.x - b.x)
}

export const BACKGROUND_CUBE_SIZE = BACKGROUND_SIZE
