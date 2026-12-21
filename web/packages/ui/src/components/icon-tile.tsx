import type { JSX } from "solid-js"
import { cn } from "../lib/cn"
import type { TileHue } from "./project-tile"
const FILL: Record<TileHue, string> = {
  orange: "bg-tile-orange ring-tile-orange-edge text-(--bellu-cube-orange-front) dark:text-(--bellu-cube-orange-top)",
  yellow: "bg-tile-yellow ring-tile-yellow-edge text-(--bellu-cube-yellow-front) dark:text-(--bellu-cube-yellow-top)",
  cyan: "bg-tile-cyan ring-tile-cyan-edge text-(--bellu-cube-cyan-front) dark:text-(--bellu-cube-cyan-top)",
  green: "bg-tile-green ring-tile-green-edge text-(--bellu-cube-green-front) dark:text-(--bellu-cube-green-top)",
  red: "bg-tile-red ring-tile-red-edge text-(--bellu-cube-red-front) dark:text-(--bellu-cube-red-top)",
  pink: "bg-tile-pink ring-tile-pink-edge text-(--bellu-cube-pink-front) dark:text-(--bellu-cube-pink-top)",
  blue: "bg-tile-blue ring-tile-blue-edge text-(--bellu-cube-blue-front) dark:text-(--bellu-cube-blue-top)",
  purple: "bg-tile-purple ring-tile-purple-edge text-(--bellu-cube-purple-front) dark:text-(--bellu-cube-purple-top)",
  grey: "bg-tile-grey ring-tile-grey-edge text-(--bellu-cube-grey-front) dark:text-(--bellu-cube-grey-side)",
}
/**
 * A glyph on a small square in the project palette: the tile's fill and edge come from the theme tiles, and the glyph
 * takes the hue's dark cube face in light themes and its lightest cube face in dark ones (the neutral grey keeps a softer one), so it stays readable in light and dark themes.
 */
export function IconTile(props: { hue: TileHue; children: JSX.Element; class?: string }) {
  return (
    <span
      aria-hidden="true"
      data-tile={props.hue}
      class={cn("inline-flex size-5 shrink-0 items-center justify-center rounded-[5px] ring-[0.5px] ring-inset", FILL[props.hue], props.class)}
    >
      {props.children}
    </span>
  )
}
