import { splitProps, type JSX } from "solid-js"

export interface InputProps extends JSX.InputHTMLAttributes<HTMLInputElement> {
  invalid?: boolean
}

export function Input(props: InputProps) {
  const [local, rest] = splitProps(props, ["invalid", "style", "type"])
  return (
    <input
      {...rest}
      type={local.type ?? "text"}
      data-component="input"
      aria-invalid={local.invalid ? "true" : undefined}
      style={{
        "font": "inherit",
        "padding": "6px 8px",
        "color": "var(--brand-text)",
        "background": "var(--brand-paper)",
        "border": "var(--brand-border-width, 1px) solid var(--brand-control-boundary, currentColor)",
        "border-radius": "var(--brand-radius, 4px)",
        "opacity": props.disabled ? "var(--brand-disabled-opacity, 0.5)" : "1",
        ...(typeof local.style === "object" ? local.style : {}),
      }}
    />
  )
}
