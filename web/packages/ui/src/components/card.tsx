import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

type DivProps = JSX.HTMLAttributes<HTMLDivElement> & { class?: string }

function part(name: string, base: string) {
  return (props: DivProps) => {
    const [local, rest] = splitProps(props, ["class"])
    return <div {...rest} data-component={name} class={cn(base, local.class)} />
  }
}

export const Card = part("card", "rounded-lg border border-border bg-surface text-surface-foreground shadow-sm")
export const CardHeader = part("card-header", "flex flex-col gap-1.5 p-6")
export const CardContent = part("card-content", "p-6 pt-0")
export const CardFooter = part("card-footer", "flex items-center p-6 pt-0")

export function CardTitle(props: JSX.HTMLAttributes<HTMLHeadingElement> & { class?: string }) {
  const [local, rest] = splitProps(props, ["class"])
  return <h3 {...rest} data-component="card-title" class={cn("text-lg font-semibold leading-none", local.class)} />
}

export function CardDescription(props: JSX.HTMLAttributes<HTMLParagraphElement> & { class?: string }) {
  const [local, rest] = splitProps(props, ["class"])
  return <p {...rest} data-component="card-description" class={cn("text-sm text-muted-foreground", local.class)} />
}
