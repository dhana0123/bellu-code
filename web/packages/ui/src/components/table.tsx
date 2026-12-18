import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

type Props<T extends HTMLElement> = JSX.HTMLAttributes<T> & { class?: string }

export function Table(props: JSX.HTMLAttributes<HTMLTableElement> & { class?: string }) {
  const [local, rest] = splitProps(props, ["class"])
  return (
    <div data-slot="table-container" class="relative w-full overflow-x-auto">
      <table data-slot="table" class={cn("w-full caption-bottom text-sm", local.class)} {...rest} />
    </div>
  )
}

export function TableHeader(props: Props<HTMLTableSectionElement>) {
  const [local, rest] = splitProps(props, ["class"])
  return <thead data-slot="table-header" class={cn("[&_tr]:border-b", local.class)} {...rest} />
}

export function TableBody(props: Props<HTMLTableSectionElement>) {
  const [local, rest] = splitProps(props, ["class"])
  return <tbody data-slot="table-body" class={cn("[&_tr:last-child]:border-0", local.class)} {...rest} />
}

export function TableRow(props: Props<HTMLTableRowElement>) {
  const [local, rest] = splitProps(props, ["class"])
  return (
    <tr
      data-slot="table-row"
      class={cn("border-b transition-colors hover:bg-muted/50 data-[state=selected]:bg-muted", local.class)}
      {...rest}
    />
  )
}

export function TableHead(props: JSX.ThHTMLAttributes<HTMLTableCellElement> & { class?: string }) {
  const [local, rest] = splitProps(props, ["class"])
  return (
    <th
      data-slot="table-head"
      class={cn("h-10 px-2 text-left align-middle font-medium whitespace-nowrap text-foreground", local.class)}
      {...rest}
    />
  )
}

export function TableCell(props: JSX.TdHTMLAttributes<HTMLTableCellElement> & { class?: string }) {
  const [local, rest] = splitProps(props, ["class"])
  return <td data-slot="table-cell" class={cn("p-2 align-middle", local.class)} {...rest} />
}
