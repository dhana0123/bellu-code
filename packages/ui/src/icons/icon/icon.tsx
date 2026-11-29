import { onMount, type ComponentProps, splitProps } from "solid-js"
import { iconNames, isIconName, getIcon, type IconName } from "../catalog"
import { brandIcons, brandIconStroke, brandIconViewBox, isBrandIconName } from "../brand-icons"
import migrationList from "../icon-migration-list.json"
import "./icon.css"

type MigrationEntry = { status: string; brandIcon?: string }

// Resolved once at module load so rendering never walks the JSON.
const migratedBrand: ReadonlyMap<string, keyof typeof brandIcons> = new Map(
  Object.entries(migrationList as Record<string, MigrationEntry>).flatMap(([name, entry]) =>
    entry.status === "migrated" && entry.brandIcon && isBrandIconName(entry.brandIcon)
      ? [[name, entry.brandIcon] as const]
      : [],
  ),
)

/** Which artwork set an icon name resolves to: the brand set when migrated, otherwise the legacy (Phosphor) set. */
export function iconSource(name: string): "brand" | "legacy" {
  return migratedBrand.has(name) ? "brand" : "legacy"
}

const spriteID = "bellucode-v2-icon-sprite"

const symbol = (name: IconName) => `bellucode-v2-icon-${name}`

let spriteInserted = false

const brandSymbol = (name: string) => `bellucode-v2-brand-icon-${name}`

function spriteContent() {
  const legacy = iconNames()
    .map((name) => `<symbol id="${symbol(name)}" viewBox="${getIcon(name).viewBox}">${getIcon(name).body}</symbol>`)
    .join("")
  const brand = Array.from(new Set(migratedBrand.values()))
    .map(
      (name) =>
        `<symbol id="${brandSymbol(name)}" viewBox="${brandIconViewBox}"><g fill="none" stroke="currentColor" stroke-width="${brandIconStroke.width}" stroke-linecap="${brandIconStroke.linecap}" stroke-linejoin="${brandIconStroke.linejoin}">${brandIcons[name]}</g></symbol>`,
    )
    .join("")
  return legacy + brand
}

function ensureSprite() {
  if (spriteInserted) return

  if (typeof document === "undefined") return
  // Hot reload preserves the DOM sprite, but its symbols may be from an older module.
  const existing = document.getElementById(spriteID)

  if (existing) {
    existing.innerHTML = spriteContent()
    spriteInserted = true

    return
  }

  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg")
  svg.id = spriteID
  svg.setAttribute("aria-hidden", "true")
  svg.setAttribute("width", "0")
  svg.setAttribute("height", "0")
  svg.style.position = "absolute"
  svg.style.overflow = "hidden"
  svg.innerHTML = spriteContent()
  document.body.insertBefore(svg, document.body.firstChild)
  spriteInserted = true
}

export interface IconProps extends ComponentProps<"svg"> {
  name: IconName | (string & {})
  size?: "small" | "normal" | "large"
}

export function Icon(props: IconProps) {
  const [split, rest] = splitProps(props, ["name", "size"])

  const iconName = (): IconName => {
    return isIconName(split.name) ? split.name : "plus"
  }

  const brand = () => migratedBrand.get(split.name)
  const viewBox = () => (brand() ? brandIconViewBox : getIcon(iconName()).viewBox)
  const pixelSize = () => (split.size === "large" ? 22 : split.size === "small" ? 16 : 18)
  onMount(ensureSprite)

  return (
    <svg
      {...rest}
      data-slot="icon-svg"
      data-directional={
        iconName() === "arrow-left" ||
        iconName() === "arrow-right" ||
        iconName() === "outline-arrow-left" ||
        iconName() === "outline-arrow-right" ||
        iconName() === "outline-chevron-right" ||
        iconName() === "chevron-left" ||
        iconName() === "chevron-right"
          ? ""
          : undefined
      }
      width={pixelSize()}
      height={pixelSize()}
      viewBox={viewBox()}
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      aria-hidden={rest["aria-hidden"] ?? "true"}
    >
      <use href={`#${brand() ? brandSymbol(brand()!) : symbol(iconName())}`} />
    </svg>
  )
}
