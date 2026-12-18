import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export interface InputProps extends JSX.InputHTMLAttributes<HTMLInputElement> {
  invalid?: boolean
  class?: string
}

export function Input(props: InputProps) {
  const [local, rest] = splitProps(props, ["invalid", "class", "type"])
  return (
    <input
      {...rest}
      type={local.type ?? "text"}
      data-component="input"
      aria-invalid={local.invalid ? "true" : undefined}
      class={cn(
        "flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm text-foreground",
        "placeholder:text-muted-foreground",
        "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        "disabled:pointer-events-none disabled:opacity-50",
        local.invalid && "border-danger",
        local.class,
      )}
    />
  )
}
