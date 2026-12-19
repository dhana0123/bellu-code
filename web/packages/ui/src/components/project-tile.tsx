import { cn } from "../lib/cn"
export type TileHue = "orange" | "yellow" | "cyan" | "green" | "red" | "pink" | "blue" | "purple" | "grey"
const FILL: Record<TileHue, string> = {
  orange: "bg-tile-orange ring-tile-orange-edge",
  yellow: "bg-tile-yellow ring-tile-yellow-edge",
  cyan: "bg-tile-cyan ring-tile-cyan-edge",
  green: "bg-tile-green ring-tile-green-edge",
  red: "bg-tile-red ring-tile-red-edge",
  pink: "bg-tile-pink ring-tile-pink-edge",
  blue: "bg-tile-blue ring-tile-blue-edge",
  purple: "bg-tile-purple ring-tile-purple-edge",
  grey: "bg-tile-grey ring-tile-grey-edge",
}
/** Top, front and side faces of the Bellu isometric block, per hue (theme tokens). */
const FACES: Record<TileHue, readonly [string, string, string]> = {
  orange: ["fill-(--bellu-cube-orange-top)", "fill-(--bellu-cube-orange-front)", "fill-(--bellu-cube-orange-side)"],
  yellow: ["fill-(--bellu-cube-yellow-top)", "fill-(--bellu-cube-yellow-front)", "fill-(--bellu-cube-yellow-side)"],
  cyan: ["fill-(--bellu-cube-cyan-top)", "fill-(--bellu-cube-cyan-front)", "fill-(--bellu-cube-cyan-side)"],
  green: ["fill-(--bellu-cube-green-top)", "fill-(--bellu-cube-green-front)", "fill-(--bellu-cube-green-side)"],
  red: ["fill-(--bellu-cube-red-top)", "fill-(--bellu-cube-red-front)", "fill-(--bellu-cube-red-side)"],
  pink: ["fill-(--bellu-cube-pink-top)", "fill-(--bellu-cube-pink-front)", "fill-(--bellu-cube-pink-side)"],
  blue: ["fill-(--bellu-cube-blue-top)", "fill-(--bellu-cube-blue-front)", "fill-(--bellu-cube-blue-side)"],
  purple: ["fill-(--bellu-cube-purple-top)", "fill-(--bellu-cube-purple-front)", "fill-(--bellu-cube-purple-side)"],
  grey: ["fill-(--bellu-cube-grey-top)", "fill-(--bellu-cube-grey-front)", "fill-(--bellu-cube-grey-side)"],
}
const SIZE = { 14: "size-3.5", 16: "size-4", 20: "size-5", 28: "size-7" } as const
export interface ProjectTileProps {
  hue: TileHue
  /** Accessible name is supplied by the row; kept for data-label and tests. */
  label: string
  size?: keyof typeof SIZE
  class?: string
}
/** A project's mark: the solid Bellu isometric block on a tile in the project's colour. */
export function ProjectTile(props: ProjectTileProps) {
  const faces = () => FACES[props.hue]
  return (
    <span
      aria-hidden="true"
      data-tile={props.hue}
      data-label={props.label}
      class={cn(
        "inline-flex shrink-0 items-center justify-center rounded-[4px] ring-[0.5px] ring-inset",
        SIZE[props.size ?? 16],
        FILL[props.hue],
        props.class,
      )}
    >
      <svg viewBox="0 0 18 18" class="size-[72%]" aria-hidden="true">
        <polygon points="9,1 16.5,5 9,9 1.5,5" class={faces()[0]} />
        <polygon points="1.5,5 9,9 9,17.5 1.5,13.5" class={faces()[1]} />
        <polygon points="9,9 16.5,5 16.5,13.5 9,17.5" class={faces()[2]} />
      </svg>
    </span>
  )
}
