import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export type ButtonVariant = "default" | "secondary" | "outline" | "ghost" | "destructive" | "link" | "primary"
export type ButtonSize = "sm" | "default" | "lg" | "icon" | "md"

export const buttonVariants: Record<ButtonVariant, string> = {
  default: "bg-primary text-primary-foreground hover:bg-primary/90",
  // Legacy alias of `default`.
  primary: "bg-primary text-primary-foreground hover:bg-primary/90",
  secondary: "bg-secondary text-secondary-foreground hover:bg-secondary/80",
  outline: "border border-border bg-background text-foreground hover:bg-accent hover:text-accent-foreground",
  ghost: "text-foreground hover:bg-accent hover:text-accent-foreground",
  destructive: "bg-danger text-danger-foreground hover:bg-danger/90",
  link: "text-primary underline-offset-4 hover:underline",
}

export const buttonSizes: Record<ButtonSize, string> = {
  sm: "h-8 px-3 text-xs",
  default: "h-9 px-4 text-sm",
  // Legacy alias of `default`.
  md: "h-9 px-4 text-sm",
  lg: "h-10 px-6 text-base",
  icon: "h-9 w-9 p-0",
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
        "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2",
        "disabled:pointer-events-none disabled:opacity-50",
        buttonVariants[local.variant ?? "default"],
        buttonSizes[local.size ?? "default"],
        local.class,
      )}
    />
  )
}
