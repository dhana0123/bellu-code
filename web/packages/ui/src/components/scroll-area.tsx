import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export interface ScrollAreaProps extends JSX.HTMLAttributes<HTMLDivElement> {
  class?: string
}

/** Scrollable region with themed thin scrollbars; focusable so keyboard users can scroll. */
export function ScrollArea(props: ScrollAreaProps) {
  const [local, rest] = splitProps(props, ["class", "children", "tabIndex"])
  return (
    <div
      data-slot="scroll-area"
      tabIndex={local.tabIndex ?? 0}
      class={cn(
        "relative overflow-auto rounded-[inherit] outline-none [scrollbar-width:thin] [scrollbar-color:var(--border)_transparent] focus-visible:ring-[3px] focus-visible:ring-ring/50",
        local.class,
      )}
      {...rest}
    >
      {local.children}
    </div>
  )
}
