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
export interface ProjectTileProps {
  hue: TileHue
  /** Accessible name is supplied by the row; kept for data-label and tests. */
  label: string
  size?: 16 | 20
  class?: string
}
export function ProjectTile(props: ProjectTileProps) {
  const size = () => props.size ?? 16
  return (
    <span
      aria-hidden="true"
      data-tile={props.hue}
      data-label={props.label}
      class={cn(
        "relative inline-flex shrink-0 items-center justify-center overflow-hidden rounded-sm ring-[0.5px] ring-inset",
        size() === 20 ? "size-5" : "size-4",
        FILL[props.hue],
        props.class,
      )}
    >
      <span class="absolute inset-0 bg-linear-to-b from-white/25 to-transparent" />
      <svg viewBox="0 0 16 16" class="relative size-full" fill="none">
        <path d="M8 3 12.5 5.5 8 8 3.5 5.5Z" class="fill-white" />
        <path d="M3.5 5.5 8 8v5L3.5 10.5Z" class="fill-white/80" />
        <path d="M12.5 5.5 8 8v5l4.5-2.5Z" class="fill-white/60" />
      </svg>
    </span>
  )
}
