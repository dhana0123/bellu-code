import { HoverCard as K } from "@kobalte/core/hover-card"
import { splitProps, type ComponentProps } from "solid-js"
import { cn } from "../lib/cn"

/** Card shown while the pointer rests on (or focus is in) its trigger; it uses the menu surface. */
export const HoverCard = (props: ComponentProps<typeof K>) => <K gutter={6} openDelay={150} closeDelay={100} {...props} />
export const HoverCardTrigger = K.Trigger

export const HoverCardContent = (props: ComponentProps<typeof K.Content>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Portal>
      <K.Content
        class={cn(
          "z-50 w-72 overflow-hidden rounded-lg border border-hairline bg-layer-2 p-1 text-foreground shadow-float",
          "data-[expanded]:animate-in data-[expanded]:fade-in-0 data-[expanded]:zoom-in-[0.97] data-[expanded]:duration-150",
          "data-[closed]:animate-out data-[closed]:fade-out-0 data-[closed]:zoom-out-[0.97] data-[closed]:duration-150",
          l.class,
        )}
        {...rest}
      />
    </K.Portal>
  )
}
