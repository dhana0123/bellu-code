import { DropdownMenu as K } from "@kobalte/core/dropdown-menu"
import { splitProps, type ComponentProps } from "solid-js"
import { cn } from "../lib/cn"

export const DropdownMenu = (props: ComponentProps<typeof K>) => <K gutter={4} {...props} />
export const DropdownMenuTrigger = K.Trigger
export const DropdownMenuGroup = K.Group

/** Surface classes shared by the dropdown and the context menu. */
export const MENU_CONTENT =
  "z-50 min-w-40 overflow-hidden rounded-lg border border-hairline bg-layer-2 p-1 text-foreground shadow-float " +
  "data-[expanded]:animate-in data-[expanded]:fade-in-0 data-[expanded]:zoom-in-[0.97] data-[expanded]:duration-150 " +
  "data-[closed]:animate-out data-[closed]:fade-out-0 data-[closed]:zoom-out-[0.97] data-[closed]:duration-150"
/** Item classes shared by the dropdown and the context menu. */
export const MENU_ITEM =
  "relative flex cursor-default select-none items-center gap-2 rounded-md px-2 py-1.5 text-[13px] leading-4 outline-none " +
  "text-foreground data-[highlighted]:bg-hover data-[highlighted]:text-foreground " +
  "data-[disabled]:pointer-events-none data-[disabled]:opacity-50"

export const DropdownMenuContent = (props: ComponentProps<typeof K.Content>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Portal>
      <K.Content class={cn(MENU_CONTENT, l.class)} {...rest} />
    </K.Portal>
  )
}

export const DropdownMenuItem = (props: ComponentProps<typeof K.Item>) => {
  const [l, rest] = splitProps(props, ["class"])
  return <K.Item class={cn(MENU_ITEM, l.class)} {...rest} />
}

export const DropdownMenuSeparator = (props: ComponentProps<typeof K.Separator>) => {
  const [l, rest] = splitProps(props, ["class"])
  return <K.Separator class={cn("-mx-1 my-1 h-px bg-hairline", l.class)} {...rest} />
}

export const DropdownMenuLabel = (props: ComponentProps<typeof K.GroupLabel>) => {
  const [l, rest] = splitProps(props, ["class"])
  return <K.GroupLabel class={cn("px-2 pt-1.5 pb-1 text-[11px] font-medium text-muted-foreground", l.class)} {...rest} />
}

export const DropdownMenuSub = K.Sub

export const DropdownMenuSubTrigger = (props: ComponentProps<typeof K.SubTrigger>) => {
  const [l, rest] = splitProps(props, ["class"])
  return <K.SubTrigger class={cn(MENU_ITEM, "justify-between data-[expanded]:bg-hover", l.class)} {...rest} />
}

export const DropdownMenuSubContent = (props: ComponentProps<typeof K.SubContent>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Portal>
      <K.SubContent class={cn(MENU_CONTENT, l.class)} {...rest} />
    </K.Portal>
  )
}
