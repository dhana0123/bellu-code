import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export interface SeparatorProps extends JSX.HTMLAttributes<HTMLDivElement> {
  orientation?: "horizontal" | "vertical"
  class?: string
}

export const separatorOrientations: Record<"horizontal" | "vertical", string> = {
  horizontal: "h-px w-full",
  vertical: "h-full w-px",
}

export function Separator(props: SeparatorProps) {
  const [local, rest] = splitProps(props, ["orientation", "class"])
  const o = () => local.orientation ?? "horizontal"
  return (
    <div
      {...rest}
      role="separator"
      aria-orientation={o()}
      data-component="separator"
      class={cn("shrink-0 bg-border", separatorOrientations[o()], local.class)}
    />
  )
}
