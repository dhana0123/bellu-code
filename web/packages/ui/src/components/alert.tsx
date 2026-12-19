import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export type AlertVariant = "default" | "destructive" | "success" | "warning" | "info"

export const alertVariants: Record<AlertVariant, string> = {
  default: "border-border bg-background text-foreground",
  destructive: "border-danger text-danger",
  success: "border-transparent bg-success text-success-foreground",
  warning: "border-transparent bg-warning text-warning-foreground",
  info: "border-transparent bg-info text-info-foreground",
}

export interface AlertProps extends JSX.HTMLAttributes<HTMLDivElement> {
  variant?: AlertVariant
  class?: string
}

export function Alert(props: AlertProps) {
  const [local, rest] = splitProps(props, ["variant", "class"])
  return (
    <div
      role="alert"
      {...rest}
      data-component="alert"
      data-variant={local.variant ?? "default"}
      class={cn("relative w-full rounded-lg border px-3 py-2.5 text-[13px]", alertVariants[local.variant ?? "default"], local.class)}
    />
  )
}

export function AlertTitle(props: JSX.HTMLAttributes<HTMLHeadingElement> & { class?: string }) {
  const [local, rest] = splitProps(props, ["class"])
  return <h5 {...rest} data-component="alert-title" class={cn("mb-1 font-medium leading-none", local.class)} />
}

export function AlertDescription(props: JSX.HTMLAttributes<HTMLParagraphElement> & { class?: string }) {
  const [local, rest] = splitProps(props, ["class"])
  return <p {...rest} data-component="alert-description" class={cn("text-[13px] opacity-90", local.class)} />
}
