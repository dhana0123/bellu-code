import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export type BadgeVariant =
  | "default" | "secondary" | "outline" | "destructive" | "success" | "warning" | "info"
  | "sev-critical" | "sev-high" | "sev-medium" | "sev-low" | "sev-info"

export const badgeVariants: Record<BadgeVariant, string> = {
  default: "border-transparent bg-primary text-primary-foreground",
  secondary: "border-transparent bg-secondary text-secondary-foreground",
  outline: "border-border text-foreground",
  destructive: "border-transparent bg-danger text-danger-foreground",
  success: "border-transparent bg-success text-success-foreground",
  warning: "border-transparent bg-warning text-warning-foreground",
  info: "border-transparent bg-info text-info-foreground",
  "sev-critical": "border-transparent bg-sev-critical text-sev-critical-foreground",
  "sev-high": "border-transparent bg-sev-high text-sev-high-foreground",
  "sev-medium": "border-transparent bg-sev-medium text-sev-medium-foreground",
  "sev-low": "border-transparent bg-sev-low text-sev-low-foreground",
  "sev-info": "border-transparent bg-sev-info text-sev-info-foreground",
}

export interface BadgeProps extends JSX.HTMLAttributes<HTMLSpanElement> {
  variant?: BadgeVariant
  class?: string
}

export function Badge(props: BadgeProps) {
  const [local, rest] = splitProps(props, ["variant", "class"])
  return (
    <span
      {...rest}
      data-component="badge"
      data-variant={local.variant ?? "default"}
      class={cn(
        "inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold",
        "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        badgeVariants[local.variant ?? "default"],
        local.class,
      )}
    />
  )
}
