import { For, splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

const FACES = ["front", "back", "right", "left", "top", "bottom"] as const

const SIZE = {
  12: "[--cube-size:12px]",
  14: "[--cube-size:14px]",
  16: "[--cube-size:16px]",
  20: "[--cube-size:20px]",
} as const

export interface CubeLoaderProps extends Omit<JSX.HTMLAttributes<HTMLSpanElement>, "style"> {
  /** Edge of the square box the loader fits in, in px. Defaults to 14. */
  size?: keyof typeof SIZE
  class?: string
}

/**
 * Thinking indicator: a solid cube in the Bellu brand red that turns on its diagonal and glows. Six CSS faces
 * in 3D; styles live in motion.css (`.cube-loader`). It stands still for reduced motion. Decorative: aria-hidden.
 */
export function CubeLoader(props: CubeLoaderProps) {
  const [local, rest] = splitProps(props, ["size", "class"])
  return (
    <span
      aria-hidden="true"
      {...rest}
      data-component="cube-loader"
      class={cn("cube-loader", SIZE[local.size ?? 14], local.class)}
    >
      <span class="cube-loader__cube">
        <For each={FACES}>{(f) => <span class={`cube-loader__face cube-loader__face--${f}`} />}</For>
      </span>
    </span>
  )
}
