import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

type InputProps = Omit<JSX.InputHTMLAttributes<HTMLInputElement>, "type">

const BASE =
  "peer relative shrink-0 cursor-pointer appearance-none border border-hairline-strong bg-background transition-colors duration-120 " +
  "hover:border-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:ring-offset-background " +
  "disabled:cursor-not-allowed disabled:opacity-50 checked:border-primary"

/**
 * Brand radio: a hairline ring that turns primary with a primary dot when checked.
 * A native input, so it keeps keyboard and form behaviour.
 */
export function Radio(props: InputProps) {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <input
      type="radio"
      data-slot="radio"
      class={cn(
        BASE,
        "size-4 rounded-full",
        "checked:bg-[radial-gradient(circle,var(--color-primary)_0_45%,transparent_50%)]",
        l.class,
      )}
      {...rest}
    />
  )
}

/** Brand checkbox: a small square that fills primary with a check mark when checked. */
export function Checkbox(props: InputProps) {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <span data-slot="checkbox" class={cn("relative inline-flex size-4 shrink-0", l.class)}>
      <input type="checkbox" class={cn(BASE, "size-4 rounded-sm checked:bg-primary")} {...rest} />
      <svg
        aria-hidden="true"
        viewBox="0 0 16 16"
        fill="none"
        stroke="currentColor"
        stroke-width="2.2"
        stroke-linecap="round"
        stroke-linejoin="round"
        class="pointer-events-none absolute inset-0 size-4 text-primary-foreground opacity-0 peer-checked:opacity-100"
      >
        <path d="M3.5 8.5l3 3 6-7" />
      </svg>
    </span>
  )
}

export interface SwitchProps {
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
  class?: string
  "aria-label"?: string
  "aria-labelledby"?: string
}

/** Brand switch: a pill track that turns primary when on, with a sliding knob. */
export function Switch(props: SwitchProps) {
  return (
    <button
      type="button"
      role="switch"
      data-slot="switch"
      aria-checked={props.checked}
      aria-label={props["aria-label"]}
      aria-labelledby={props["aria-labelledby"]}
      disabled={props.disabled}
      onClick={() => props.onChange(!props.checked)}
      class={cn(
        "relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border border-transparent transition-colors duration-150",
        "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:ring-offset-background",
        "disabled:cursor-not-allowed disabled:opacity-50",
        props.checked ? "bg-primary" : "bg-layer-3",
        props.class,
      )}
    >
      <span
        aria-hidden="true"
        class={cn(
          "pointer-events-none block size-4 rounded-full shadow-sm transition-transform duration-150",
          props.checked ? "translate-x-4 bg-primary-foreground" : "translate-x-0.5 bg-foreground",
        )}
      />
    </button>
  )
}
