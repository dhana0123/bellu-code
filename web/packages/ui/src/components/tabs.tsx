import { Tabs as K } from "@kobalte/core/tabs"
import { splitProps, type ComponentProps } from "solid-js"
import { cn } from "../lib/cn"

export const TabsRoot = (props: ComponentProps<typeof K>) => {
  const [l, rest] = splitProps(props, ["class"])
  return <K class={cn("flex flex-col gap-2", l.class)} {...rest} />
}

export const TabsList = (props: ComponentProps<typeof K.List>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.List
      class={cn("relative inline-flex items-center gap-1 rounded-md bg-muted p-1 text-muted-foreground", l.class)}
      {...rest}
    />
  )
}

export const TabsTrigger = (props: ComponentProps<typeof K.Trigger>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Trigger
      class={cn(
        "inline-flex items-center justify-center whitespace-nowrap rounded-sm px-3 py-1 text-sm font-medium transition-colors",
        "hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        "disabled:pointer-events-none disabled:opacity-50",
        "data-[selected]:bg-background data-[selected]:text-foreground data-[selected]:shadow-sm",
        l.class,
      )}
      {...rest}
    />
  )
}

export const TabsContent = (props: ComponentProps<typeof K.Content>) => {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <K.Content
      class={cn("focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring", l.class)}
      {...rest}
    />
  )
}
