import { Popover as K } from "@kobalte/core/popover"
import { splitProps, type ComponentProps } from "solid-js"
import { cn } from "../lib/cn"

export const Popover = (props: ComponentProps<typeof K>) => <K gutter={4} {...props} />
export const PopoverTrigger = K.Trigger
export const PopoverAnchor = K.Anchor
export const PopoverTitle = K.Title
export const PopoverDescription = K.Description
export const PopoverCloseButton = K.CloseButton

/** Floating panel: rounded-xl, shadow-float, slides 8px down and fades in over 150ms. */
export const PopoverContent = (props: ComponentProps<typeof K.Content>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Portal>
      <K.Content
        class={cn(
          "z-50 rounded-xl bg-surface p-1.5 text-surface-foreground shadow-float outline-none",
          "data-[expanded]:animate-in data-[expanded]:fade-in-0 data-[expanded]:slide-in-from-top-2 data-[expanded]:duration-150 data-[expanded]:ease-out",
          "data-[closed]:animate-out data-[closed]:fade-out-0 data-[closed]:slide-out-to-top-2 data-[closed]:duration-150",
          "motion-reduce:animate-none",
          l.class,
        )}
        {...rest}
      />
    </K.Portal>
  )
}
