import { Tooltip as K } from "@kobalte/core/tooltip"
import { splitProps, type ComponentProps } from "solid-js"
import { cn } from "../lib/cn"

export const Tooltip = (props: ComponentProps<typeof K>) => <K gutter={4} openDelay={300} closeDelay={0} {...props} />
export const TooltipTrigger = K.Trigger

export const TooltipContent = (props: ComponentProps<typeof K.Content>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Portal>
      <K.Content
        class={cn(
          "z-50 overflow-hidden rounded-md border border-border bg-popover px-2 py-1 text-xs text-popover-foreground shadow-md",
          "data-[expanded]:animate-in data-[expanded]:fade-in-0 data-[expanded]:zoom-in-[0.97] data-[expanded]:duration-150",
          "data-[closed]:animate-out data-[closed]:fade-out-0 data-[closed]:zoom-out-[0.97] data-[closed]:duration-150",
          l.class,
        )}
        {...rest}
      />
    </K.Portal>
  )
}
