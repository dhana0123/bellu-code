import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export interface TextareaProps extends JSX.TextareaHTMLAttributes<HTMLTextAreaElement> {
  invalid?: boolean
  class?: string
}

export function Textarea(props: TextareaProps) {
  const [local, rest] = splitProps(props, ["invalid", "class"])
  return (
    <textarea
      {...rest}
      data-component="textarea"
      aria-invalid={local.invalid ? "true" : undefined}
      class={cn(
        "flex min-h-[72px] w-full rounded-md border border-hairline-strong bg-layer-2/60 px-2.5 py-2 text-[13px] leading-5 text-foreground",
        "transition-colors duration-120 hover:bg-layer-2 focus-visible:bg-layer-2",
        "placeholder:text-muted-foreground",
        "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        "disabled:pointer-events-none disabled:opacity-50",
        local.invalid && "border-danger",
        local.class,
      )}
    />
  )
}
