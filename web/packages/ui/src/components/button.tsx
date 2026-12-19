import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export type ButtonVariant = "default" | "secondary" | "outline" | "ghost" | "destructive" | "link" | "primary"
export type ButtonSize = "sm" | "default" | "lg" | "icon" | "md"

export const buttonVariants: Record<ButtonVariant, string> = {
  default: "bg-primary text-primary-foreground hover:bg-primary/90",
  // Legacy alias of `default`.
  primary: "bg-primary text-primary-foreground hover:bg-primary/90",
  secondary: "bg-layer-3 text-foreground hover:bg-hover",
  outline: "border border-hairline-strong bg-transparent text-foreground hover:bg-hover",
  ghost: "text-foreground hover:bg-hover",
  destructive: "bg-danger text-danger-foreground hover:bg-danger/90",
  link: "text-primary underline-offset-4 hover:underline",
}

export const buttonSizes: Record<ButtonSize, string> = {
  sm: "h-7 gap-1.5 px-2.5 text-[12px]",
  default: "h-8 px-3 text-[13px]",
  // Legacy alias of `default`.
  md: "h-8 px-3 text-[13px]",
  lg: "h-10 px-5 text-[14px]",
  icon: "size-8 p-0",
}

export interface ButtonProps extends JSX.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: ButtonSize
  class?: string
}

export function Button(props: ButtonProps) {
  const [local, rest] = splitProps(props, ["variant", "size", "class", "type"])
  return (
    <button
      {...rest}
      type={local.type ?? "button"}
      data-component="button"
      data-variant={local.variant ?? "default"}
      data-size={local.size ?? "default"}
      class={cn(
        "inline-flex items-center justify-center gap-2 whitespace-nowrap rounded-md font-medium transition-colors",
        "leading-4 transition-colors duration-120",
        "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        "disabled:pointer-events-none disabled:opacity-50",
        buttonVariants[local.variant ?? "default"],
        buttonSizes[local.size ?? "default"],
        local.class,
      )}
    />
  )
}
