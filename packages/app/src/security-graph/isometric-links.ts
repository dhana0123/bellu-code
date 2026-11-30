import { ISO_COS, ISO_SLOPE } from "./isometric-geometry"
import type { IsoPoint } from "./isometric-layout"
import type { GraphData, GraphEdge } from "./model"

/** One straight run (2 points) or one bend between two runs (3 points). */
export type IsoLink = { points: readonly IsoPoint[] }
export type RoutedEdge = { edge: GraphEdge; link: IsoLink }

/** Edge length of a cube, matching the website scene. A cube is a hexagon of half-width `size * cos(30°)`. */
export const ISO_CUBE_SIZE = 50

/**
 * Pure. Splits (dx, dy) into a down-right run and an up-right run, both at 30°, meeting at one corner. A run that
 * would be empty is dropped, so the link has one or two runs. The first and last points sit on the cube boundary
 * instead of the centre: a 30° run leaves a cube through a side vertex, `size * cos(30°)` to the side of the centre.
 */
export function routeIsometricLink(
  from: IsoPoint,
  to: IsoPoint,
  size: number = ISO_CUBE_SIZE,
  /** Take the up-right run first. The two orders give the two L-shapes between the same cubes. */
  upFirst = false,
): IsoLink {
  const dx = to.x - from.x
  const dy = to.y - from.y
  const down = (dx + dy / ISO_SLOPE) / 2
  const up = dx - down
  const eps = 1e-6
  // Slope sign: +1 for the down-right run, -1 for the up-right run.
  const order = [
    { length: down, dir: 1 },
    { length: up, dir: -1 },
  ]
  const runs = (upFirst ? order.reverse() : order).filter((run) => Math.abs(run.length) > eps)
  if (runs.length === 0) return { points: [from, to] }
  const reach = size * ISO_COS
  const first = runs[0]
  const last = runs[runs.length - 1]
  // Trim by the cube reach, but never past the middle of a lone run.
  const limit = runs.length === 1 ? 2 : 1
  const trimStart = Math.sign(first.length) * Math.min(reach, Math.abs(first.length) / limit)
  const trimEnd = Math.sign(last.length) * Math.min(reach, Math.abs(last.length) / limit)
  const start = { x: from.x + trimStart, y: from.y + trimStart * first.dir * ISO_SLOPE }
  const end = { x: to.x - trimEnd, y: to.y - trimEnd * last.dir * ISO_SLOPE }
  if (runs.length === 1) return { points: [start, end] }
  const corner = { x: from.x + first.length, y: from.y + first.length * first.dir * ISO_SLOPE }
  return { points: [start, corner, end] }
}

function distance(p: IsoPoint, a: IsoPoint, b: IsoPoint) {
  const dx = b.x - a.x
  const dy = b.y - a.y
  const length = dx * dx + dy * dy
  const t = length === 0 ? 0 : Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / length))
  return Math.hypot(p.x - (a.x + t * dx), p.y - (a.y + t * dy))
}

/** How many other cubes a link passes through or bends on. */
function hits(link: IsoLink, cubes: readonly IsoPoint[], size: number) {
  const radius = size * 0.8
  return cubes.filter((cube) => link.points.slice(1).some((point, i) => distance(cube, link.points[i]!, point) < radius))
    .length
}

/**
 * One link per edge whose source and target both have a position, in edge order. Of the two L-shapes between a pair
 * of cubes, each link takes the one that runs through fewer other cubes, so a link never bends on top of a cube.
 */
export function routeIsometricLinks(
  data: GraphData,
  positions: ReadonlyMap<string, IsoPoint>,
  size: number = ISO_CUBE_SIZE,
): RoutedEdge[] {
  return data.edges.flatMap((edge) => {
    const from = positions.get(edge.source)
    const to = positions.get(edge.target)
    if (!from || !to) return []
    const others = [...positions].filter(([id]) => id !== edge.source && id !== edge.target).map(([, at]) => at)
    const downFirst = routeIsometricLink(from, to, size)
    const upFirst = routeIsometricLink(from, to, size, true)
    const link = hits(upFirst, others, size) < hits(downFirst, others, size) ? upFirst : downFirst
    return [{ edge, link }]
  })
}
