import { Dialog as K } from "@kobalte/core/dialog"
import { splitProps, type ComponentProps } from "solid-js"
import { cn } from "../lib/cn"
import { Dialog, DialogClose, DialogDescription, DialogTitle, DialogTrigger } from "./dialog"

export const BottomSheet = Dialog
export const BottomSheetTrigger = DialogTrigger
export const BottomSheetClose = DialogClose
export const BottomSheetTitle = DialogTitle
export const BottomSheetDescription = DialogDescription

export const BottomSheetOverlay = (props: ComponentProps<typeof K.Overlay>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Overlay
      class={cn(
        "fixed inset-0 z-50 bg-black/50",
        "data-[expanded]:animate-in data-[expanded]:fade-in-0 data-[expanded]:duration-[240ms] data-[expanded]:ease-out",
        "data-[closed]:animate-out data-[closed]:fade-out-0 data-[closed]:duration-[200ms] data-[closed]:ease-in",
        "motion-reduce:animate-none",
        l.class,
      )}
      {...rest}
    />
  )
}

export const BottomSheetContent = (props: ComponentProps<typeof K.Content>) => {
  const [l, rest] = splitProps(props, ["class", "children"])
  return (
    <K.Portal>
      <BottomSheetOverlay />
      <div class="pointer-events-none fixed inset-x-0 bottom-0 z-50 flex justify-center">
        <K.Content
          class={cn(
            "pointer-events-auto flex w-full max-h-[min(75dvh,calc(100vh-16px))] flex-col overflow-hidden",
            "rounded-t-[16px] bg-canvas p-3 text-foreground shadow-float",
            "data-[expanded]:animate-in data-[expanded]:slide-in-from-bottom-full data-[expanded]:duration-[240ms] data-[expanded]:ease-settle",
            "data-[closed]:animate-out data-[closed]:slide-out-to-bottom-full data-[closed]:duration-[200ms] data-[closed]:ease-settle",
            "motion-reduce:animate-none",
            l.class,
          )}
          {...rest}
        >
          <div data-slot="bottom-sheet-handle" aria-hidden="true" class="-mt-3 flex h-7 shrink-0 items-center justify-center">
            <div class="h-1 w-8 rounded-full bg-border" />
          </div>
          <div class="min-h-0 flex-1 overflow-y-auto">{l.children}</div>
        </K.Content>
      </div>
    </K.Portal>
  )
}
