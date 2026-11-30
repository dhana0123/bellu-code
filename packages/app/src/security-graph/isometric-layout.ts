import { chainLayout, radialLayout, type LayoutKind, type Point } from "./layout"
import type { GraphData } from "./model"
export type IsoPoint = { x: number; y: number }
export type IsoLayout = { positions: ReadonlyMap<string, IsoPoint>; size: { width: number; height: number } }
/** Edge length of one lattice step on screen, in pixels. */
const SIZE = 84
/** Horizontal half-width of a lattice step at 30°. */
const H = SIZE * Math.cos(Math.PI / 6)
/** Room around the outermost cubes, including the label under the lowest one. */
const PAD = { x: SIZE * 1.6, top: SIZE * 1.2, bottom: SIZE * 2 }
/** Lattice cells between neighbours of the packed (force) layout. Two leaves room for a label between cubes. */
const STRIDE = 2
/** Layout units per lattice cell when the radial and chain layouts are snapped to the lattice. */
const RADIAL_UNIT = 85
const CHAIN_UNIT = { x: 120, y: 75 }
/**
 * Pure and deterministic. Nodes are ordered by the rule of the lens (`layoutFor`): packed rows grouped by kind for
 * `force`, rings for `radial`, ranked columns for `chain`. Each node takes an integer `(ix, iy)` lattice cell, a node
 * whose cell is taken moves to the nearest free one, and the cells are projected to screen points at 30°.
 */
export function computeIsometricLayout(data: GraphData, lensKind: LayoutKind): IsoLayout {
  if (data.nodes.length === 0) return { positions: new Map(), size: { width: 0, height: 0 } }
  const wanted = target(data, lensKind)
  const taken = new Set<string>()
  const cells = new Map<string, { ix: number; iy: number }>()
  data.nodes.forEach((node) => {
    const want = wanted.get(node.id) ?? { ix: 0, iy: 0 }
    const cell = free(want.ix, want.iy, taken)
    taken.add(key(cell.ix, cell.iy))
    cells.set(node.id, cell)
  })
  const raw = [...cells].map(([id, cell]) => ({ id, x: (cell.ix - cell.iy) * H, y: (cell.ix + cell.iy) * (SIZE / 2) }))
  const minX = Math.min(...raw.map((p) => p.x))
  const maxX = Math.max(...raw.map((p) => p.x))
  const minY = Math.min(...raw.map((p) => p.y))
  const maxY = Math.max(...raw.map((p) => p.y))
  const positions = new Map<string, IsoPoint>(
    raw.map((p) => [p.id, { x: p.x - minX + PAD.x, y: p.y - minY + PAD.top }]),
  )
  return { positions, size: { width: maxX - minX + PAD.x * 2, height: maxY - minY + PAD.top + PAD.bottom } }
}
type Cell = { ix: number; iy: number }
/** The lattice cell each node would like, before collisions. */
function target(data: GraphData, kind: LayoutKind): Map<string, Cell> {
  const out = new Map<string, Cell>()
  if (kind === "radial") {
    radialLayout(data).positions.forEach((p: Point, id) =>
      out.set(id, { ix: Math.round(p.x / RADIAL_UNIT), iy: Math.round(p.y / RADIAL_UNIT) }),
    )
    return out
  }
  if (kind === "chain") {
    chainLayout(data).positions.forEach((p: Point, id) =>
      out.set(id, { ix: Math.round(p.x / CHAIN_UNIT.x), iy: Math.round(p.y / CHAIN_UNIT.y) }),
    )
    return out
  }
  // Packed rows: nodes grouped by kind (kinds in order of first appearance), each kind starting a new row.
  const groups = new Map<string, string[]>()
  data.nodes.forEach((node) => groups.set(node.kind, [...(groups.get(node.kind) ?? []), node.id]))
  const columns = Math.max(3, Math.ceil(Math.sqrt(data.nodes.length * 1.4)))
  let row = 0
  groups.forEach((ids) => {
    ids.forEach((id, at) => out.set(id, { ix: (at % columns) * STRIDE, iy: (row + Math.floor(at / columns)) * STRIDE }))
    row += Math.ceil(ids.length / columns)
  })
  return out
}
/** The wanted cell if free, otherwise the first free cell on the nearest ring around it, scanned in a fixed order. */
function free(ix: number, iy: number, taken: ReadonlySet<string>): Cell {
  if (!taken.has(key(ix, iy))) return { ix, iy }
  for (let ring = 1; ; ring++) {
    for (let dx = -ring; dx <= ring; dx++) {
      for (let dy = -ring; dy <= ring; dy++) {
        if (Math.max(Math.abs(dx), Math.abs(dy)) !== ring) continue
        if (!taken.has(key(ix + dx, iy + dy))) return { ix: ix + dx, iy: iy + dy }
      }
    }
  }
}
function key(ix: number, iy: number) {
  return `${ix},${iy}`
}
