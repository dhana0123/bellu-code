import { For, splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

const CELLS = Array.from({ length: 9 }, (_, i) => ({ row: Math.floor(i / 3), col: i % 3 }))

export interface IsoLoaderProps extends JSX.HTMLAttributes<HTMLSpanElement> {
  /** Edge of the square box the loader fits in, in px. Defaults to 16. */
  size?: number
  class?: string
}

/**
 * Busy indicator: a 3×3 grid laid flat in isometric view that turns slowly while its cells rise and fall in a
 * diagonal wave. Drawn in currentColor; styles live in motion.css (`.iso-loader`). Decorative: aria-hidden.
 */
export function IsoLoader(props: IsoLoaderProps) {
  const [local, rest] = splitProps(props, ["size", "class", "style"])
  return (
    <span
      aria-hidden="true"
      {...rest}
      data-component="iso-loader"
      class={cn("iso-loader", local.class)}
      style={{ "--iso-size": `${local.size ?? 16}px`, ...(typeof local.style === "object" ? local.style : {}) }}
    >
      <span class="iso-loader__plane">
        <For each={CELLS}>
          {(c) => <span class="iso-loader__cell" style={{ "--iso-step": c.row + c.col }} />}
        </For>
      </span>
    </span>
  )
}
