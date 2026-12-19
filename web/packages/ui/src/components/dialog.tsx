import { Dialog as K } from "@kobalte/core/dialog"
import { splitProps, type ComponentProps } from "solid-js"
import { cn } from "../lib/cn"

export const Dialog = K
export const DialogTrigger = K.Trigger
export const DialogClose = K.CloseButton

export const DialogOverlay = (props: ComponentProps<typeof K.Overlay>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Overlay
      class={cn(
        "fixed inset-0 z-50 bg-black/40",
        "data-[expanded]:animate-in data-[expanded]:fade-in-0 data-[expanded]:duration-150",
        "data-[closed]:animate-out data-[closed]:fade-out-0 data-[closed]:duration-150",
        l.class,
      )}
      {...rest}
    />
  )
}

export const DialogContent = (props: ComponentProps<typeof K.Content>) => {
  const [l, rest] = splitProps(props, ["class", "children"])
  return (
    <K.Portal>
      <DialogOverlay />
      <div class="fixed inset-0 z-50 flex items-center justify-center p-4 pointer-events-none">
        <K.Content
          class={cn(
            "pointer-events-auto grid max-h-[calc(100vh-2rem)] w-full max-w-md gap-4 overflow-y-auto rounded-lg border border-hairline bg-layer-1 p-5 text-[13px] text-foreground shadow-float",
            "data-[expanded]:animate-in data-[expanded]:fade-in-0 data-[expanded]:zoom-in-[0.97] data-[expanded]:duration-150",
            "data-[closed]:animate-out data-[closed]:fade-out-0 data-[closed]:zoom-out-[0.97] data-[closed]:duration-150",
            l.class,
          )}
          {...rest}
        >
          {l.children}
        </K.Content>
      </div>
    </K.Portal>
  )
}

export const DialogHeader = (props: ComponentProps<"div">) => {
  const [l, rest] = splitProps(props, ["class"])
  return <div class={cn("flex flex-col gap-1", l.class)} {...rest} />
}

export const DialogFooter = (props: ComponentProps<"div">) => {
  const [l, rest] = splitProps(props, ["class"])
  return <div class={cn("flex items-center justify-end gap-2 pt-1", l.class)} {...rest} />
}

export const DialogTitle = (props: ComponentProps<typeof K.Title>) => {
  const [l, rest] = splitProps(props, ["class"])
  return <K.Title class={cn("text-[15px] font-semibold leading-5", l.class)} {...rest} />
}

export const DialogDescription = (props: ComponentProps<typeof K.Description>) => {
  const [l, rest] = splitProps(props, ["class"])
  return <K.Description class={cn("text-[13px] leading-5 text-muted-foreground", l.class)} {...rest} />
}
