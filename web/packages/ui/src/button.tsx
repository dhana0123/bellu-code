import { splitProps, type JSX } from "solid-js"

export type ButtonVariant = "primary" | "secondary" | "ghost"
export type ButtonSize = "sm" | "md"

export interface ButtonProps extends JSX.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: ButtonSize
}

const base = {
  "border-radius": "var(--brand-radius, 4px)",
  "font": "inherit",
  "cursor": "pointer",
  "border": "var(--brand-border-width, 1px) solid var(--brand-control-boundary, currentColor)",
} as const

export function Button(props: ButtonProps) {
  const [local, rest] = splitProps(props, ["variant", "size", "style", "type"])
  const variant = () => local.variant ?? "secondary"
  const size = () => local.size ?? "md"
  return (
    <button
      {...rest}
      type={local.type ?? "button"}
      data-component="button"
      data-variant={variant()}
      data-size={size()}
      style={{
        ...base,
        "padding": size() === "sm" ? "2px 8px" : "6px 12px",
        "background":
          variant() === "primary" ? "var(--brand-ink)" : variant() === "ghost" ? "transparent" : "var(--brand-paper)",
        "color": variant() === "primary" ? "var(--brand-paper)" : "var(--brand-text)",
        "opacity": props.disabled ? "var(--brand-disabled-opacity, 0.5)" : "1",
        ...(typeof local.style === "object" ? local.style : {}),
      }}
    />
  )
}
