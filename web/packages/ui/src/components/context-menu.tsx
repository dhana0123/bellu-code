import { ContextMenu as K } from "@kobalte/core/context-menu"
import { splitProps, type ComponentProps } from "solid-js"
import { cn } from "../lib/cn"
import { MENU_CONTENT, MENU_ITEM } from "./dropdown-menu"

/** Menu opened by a right click (or the context-menu key) on its trigger; it looks like the dropdown menu. */
export const ContextMenu = K
export const ContextMenuTrigger = K.Trigger
export const ContextMenuGroup = K.Group

export const ContextMenuContent = (props: ComponentProps<typeof K.Content>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Portal>
      <K.Content class={cn(MENU_CONTENT, l.class)} {...rest} />
    </K.Portal>
  )
}

export const ContextMenuItem = (props: ComponentProps<typeof K.Item>) => {
  const [l, rest] = splitProps(props, ["class"])
  return <K.Item class={cn(MENU_ITEM, l.class)} {...rest} />
}

export const ContextMenuSeparator = (props: ComponentProps<typeof K.Separator>) => {
  const [l, rest] = splitProps(props, ["class"])
  return <K.Separator class={cn("-mx-1 my-1 h-px bg-hairline", l.class)} {...rest} />
}
