import { For, Show, type JSX } from "solid-js"
import { brandIcons, brandIconStroke, brandIconViewBox, type BrandIconName } from "./brand/brand-icons"
import { ecosystemLogos } from "./icons/ecosystem-logos"

export type EcosystemLogoName = keyof typeof ecosystemLogos
export type IconName = BrandIconName | `ecosystem:${EcosystemLogoName}`

export interface IconProps extends Omit<JSX.SvgSVGAttributes<SVGSVGElement>, "viewBox" | "children"> {
  name: IconName
  size?: number
  /** Accessible name. Without it the icon is hidden from assistive technology. */
  "aria-label"?: string
}

function isEcosystem(name: IconName): name is `ecosystem:${EcosystemLogoName}` {
  return name.startsWith("ecosystem:")
}

export function Icon(props: IconProps) {
  const size = () => props.size ?? 18
  const a11y = () => (props["aria-label"] ? { role: "img" as const } : { "aria-hidden": "true" as const })
  const rest = () => {
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    const { name, size: _size, ...others } = props
    return others
  }
  return (
    <Show
      when={isEcosystem(props.name) && ecosystemLogos[props.name.slice("ecosystem:".length) as EcosystemLogoName]}
      fallback={
        <svg
          {...rest()}
          {...a11y()}
          data-icon={props.name}
          viewBox={brandIconViewBox}
          width={size()}
          height={size()}
          fill="none"
          stroke="currentColor"
          stroke-width={brandIconStroke.width}
          stroke-linecap={brandIconStroke.linecap}
          stroke-linejoin={brandIconStroke.linejoin}
          // Brand icon bodies are static, hand-maintained markup from brand-icons.ts, never user input.
          innerHTML={brandIcons[props.name as BrandIconName] ?? ""}
        />
      }
    >
      {(logo) => (
        <svg
          {...rest()}
          {...a11y()}
          data-icon={props.name}
          viewBox={logo().viewBox}
          width={size()}
          height={size()}
        >
          <For each={logo().paths as readonly { d: string; fill?: string }[]}>
            {(p) => <path d={p.d} fill={p.fill ?? "currentColor"} />}
          </For>
        </svg>
      )}
    </Show>
  )
}
