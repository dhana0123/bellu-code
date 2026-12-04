import type { Icon } from "@bellucode/ui/icon"
import type { ComponentProps, JSX } from "solid-js"
// Settings page icons in the Bellu "logo style" (docs/branding): a pastel square with a solid black symbol, built like
// the logo (a coloured square with black marks). Colour follows the sidebar group via data-hue; the colours come from
// CSS (landing-theme.css) from the --brand-pastel-* and --brand-ink tokens, so they follow the active theme.
const themes = {
  pink: "pink",
  purple: "purple",
  blue: "blue",
  green: "green",
  grey: "grey",
} as const

const white = "var(--nav-icon-glyph)" // symbol colour (black in the brand theme)

// Keyed by the page's regular icon name, so plugin pages that reuse one get the same symbol.
const glyphs: Record<string, { theme: keyof typeof themes; draw: () => JSX.Element; scale?: number }> = {
  // Security: shield with a core dot
  "security-graph": {
    scale: 1,
    theme: "pink",
    draw: () => (
      <>
        <path d="M9 3.5 14 5.25v3.5c0 2.8-2.1 4.8-5 5.75C6.1 13.55 4 11.55 4 8.75v-3.5z" />
        <rect x="8" y="7.25" width="2" height="2" style={{ fill: white, stroke: "none" }} />
      </>
    ),
  },
  // Extensions: three blocks and a plus
  extensions: {
    scale: 1,
    theme: "pink",
    draw: () => (
      <>
        <rect x="4" y="4" width="4" height="4" style={{ fill: white, stroke: "none" }} />
        <rect x="10" y="4" width="4" height="4" style={{ fill: white, stroke: "none" }} />
        <rect x="4" y="10" width="4" height="4" style={{ fill: white, stroke: "none" }} />
        <path d="M12 10v4M10 12h4" />
      </>
    ),
  },
  // Models: chip
  models: {
    theme: "purple",
    draw: () => (
      <>
        <rect x="6" y="6" width="6" height="6" />
        <path d="M7.5 4v1.5M10.5 4v1.5M7.5 12.5V14M10.5 12.5V14M4 7.5h1.5M4 10.5h1.5M12.5 7.5H14M12.5 10.5H14" />
      </>
    ),
  },
  // Providers: plug
  providers: {
    theme: "purple",
    draw: () => (
      <>
        <path d="M7.25 4v2M10.75 4v2" />
        <path d="M5.5 6.25h7V8a3.5 3.5 0 0 1-7 0z" />
        <path d="M9 11.75V14" />
      </>
    ),
  },
  // Projects: folder
  folder: {
    scale: 1,
    theme: "blue",
    draw: () => <path d="M3.5 4.5h4l1.5 1.75h5.5v7.75h-11z" />,
  },
  // Workspaces: branching worktree
  "outline-worktree": {
    theme: "blue",
    draw: () => (
      <>
        <rect x="4.5" y="4" width="3" height="3" style={{ fill: white, stroke: "none" }} />
        <rect x="4.5" y="11" width="3" height="3" style={{ fill: white, stroke: "none" }} />
        <rect x="10.5" y="7.5" width="3" height="3" style={{ fill: white, stroke: "none" }} />
        <path d="M6 7v4M6 9h4.5" />
      </>
    ),
  },
  // Appearance: half-filled contrast circle
  appearance: {
    theme: "green",
    draw: () => (
      <>
        <circle cx="9" cy="9" r="4.5" />
        <path d="M9 4.5a4.5 4.5 0 0 1 0 9z" style={{ fill: white, stroke: "none" }} />
      </>
    ),
  },
  // Preferences: sliders
  sliders: {
    theme: "green",
    draw: () => (
      <>
        <path d="M4.5 6h9M4.5 9h9M4.5 12h9" />
        <rect x="6" y="4.75" width="2.5" height="2.5" style={{ fill: white, stroke: "none" }} />
        <rect x="9.75" y="7.75" width="2.5" height="2.5" style={{ fill: white, stroke: "none" }} />
        <rect x="7" y="10.75" width="2.5" height="2.5" style={{ fill: white, stroke: "none" }} />
      </>
    ),
  },
  // Shortcuts: keyboard
  keyboard: {
    theme: "green",
    draw: () => (
      <>
        <rect x="4" y="5.75" width="10" height="6.5" />
        <path d="M6.25 8h.5M8.75 8h.5M11.25 8h.5M7 10.25h4" />
      </>
    ),
  },
  // Notifications: bell
  notifications: {
    theme: "green",
    draw: () => (
      <>
        <path d="M6 11.75V8.5a3 3 0 0 1 6 0v3.25l.75.75h-7.5z" />
        <path d="M8 14.25h2" />
      </>
    ),
  },
  // Server: two stacked units
  server: {
    theme: "grey",
    draw: () => (
      <>
        <rect x="4.5" y="4.5" width="9" height="3.5" />
        <rect x="4.5" y="10" width="9" height="3.5" />
        <path d="M6.5 6.25h.5M6.5 11.75h.5" />
      </>
    ),
  },
  // Experimental: flask
  flask: {
    theme: "grey",
    draw: () => (
      <>
        <path d="M7 4h4M7.75 4v3.25L4.75 13.5h8.5l-3-6.25V4" />
        <path d="M6.25 11h5.5" />
      </>
    ),
  },
  // About: info
  info: {
    theme: "grey",
    draw: () => (
      <>
        <path d="M9 8.25V13" />
        <rect x="8.25" y="4.75" width="1.5" height="1.5" style={{ fill: white, stroke: "none" }} />
      </>
    ),
  },
}

// Home page utility links (logo style, system grey)
Object.assign(glyphs, {
  // Settings: gear as a square cog with four teeth
  "settings-gear": {
    scale: 1,
    theme: "grey",
    draw: () => (
      <>
        <rect x="5" y="5" width="8" height="8" />
        <path d="M9 3v2M9 13v2M3 9h2M13 9h2" />
        <rect x="8" y="8" width="2" height="2" style={{ fill: white, stroke: "none" }} />
      </>
    ),
  },
  // Help: question mark
  help: {
    scale: 1,
    theme: "grey",
    draw: () => (
      <>
        <path d="M6 6.5a3 3 0 1 1 4.6 2.5c-.9.5-1.6 1.1-1.6 2.1v.4" />
        <rect x="8.25" y="13" width="1.75" height="1.75" style={{ fill: white, stroke: "none" }} />
      </>
    ),
  },
} satisfies typeof glyphs)

// Main navigation (top bar, sidebar, mobile menu)
Object.assign(glyphs, {
  // Home: four tiles
  "grid-plus": {
    theme: "blue",
    draw: () => (
      <>
        <rect x="4.5" y="4.5" width="3.5" height="3.5" />
        <rect x="10" y="4.5" width="3.5" height="3.5" />
        <rect x="4.5" y="10" width="3.5" height="3.5" />
        <rect x="10" y="10" width="3.5" height="3.5" />
      </>
    ),
  },
  // Search: square lens and handle
  "magnifying-glass": {
    scale: 1,
    theme: "grey",
    draw: () => (
      <>
        <circle cx="8" cy="8" r="4.5" />
        <path d="M11.25 11.25l3.25 3.25" />
      </>
    ),
  },
  // Security: shield with a core dot (same as Security Graph)
  "security-dashboard": glyphs["security-graph"],
  // Add project: folder with a plus
  "folder-add-left": {
    scale: 1,
    theme: "blue",
    draw: () => (
      <>
        <path d="M3.5 4.5h4l1.5 1.75h5.5v7.75h-11z" />
        <path d="M9 8v4M7 10h4" />
      </>
    ),
  },
  // New session: plus (top bar) and pencil (sidebar row)
  plus: {
    theme: "green",
    scale: 1,
    draw: () => <path d="M9 3.5v11M3.5 9h11" />,
  },
  edit: {
    theme: "green",
    draw: () => (
      <>
        <path d="M5 13l.5-2.5 6-6 2 2-6 6z" />
        <path d="M4.5 14.25h9" />
      </>
    ),
  },
} satisfies typeof glyphs)

// Symbols for the Security pages and the main menu that have no tile icon yet.
Object.assign(glyphs, {
  // Findings: lens with a core
  "security-findings": {
    theme: "pink",
    draw: () => (
      <>
        <circle cx="8" cy="8" r="3.5" />
        <path d="M10.75 10.75l3 3" />
        <rect x="7" y="7" width="2" height="2" style={{ fill: white, stroke: "none" }} />
      </>
    ),
  },
  // SBOM: document with lines
  "security-sbom": {
    theme: "pink",
    draw: () => (
      <>
        <rect x="4.5" y="3.5" width="9" height="11" />
        <path d="M7 7h4M7 9.5h4M7 12h2" />
      </>
    ),
  },
  // Scanners: scan frame with a line
  "security-scanners": {
    theme: "pink",
    draw: () => (
      <>
        <path d="M4 7V4h3M11 4h3v3M14 11v3h-3M7 14H4v-3" />
        <path d="M6 9h6" />
      </>
    ),
  },
  // Issues: warning triangle
  "security-issues": {
    theme: "pink",
    draw: () => (
      <>
        <path d="M9 3.75 14.5 13.5h-11z" />
        <path d="M9 7.5v2.5" />
        <rect x="8.25" y="11" width="1.5" height="1.5" style={{ fill: white, stroke: "none" }} />
      </>
    ),
  },
  // Threat score: gauge
  "security-threat": {
    theme: "pink",
    draw: () => (
      <>
        <path d="M3.75 13.5a5.25 5.25 0 0 1 10.5 0z" />
        <path d="M9 13.5l2.25-3.5" />
      </>
    ),
  },
  // Agents: robot head
  "security-agents": {
    theme: "pink",
    draw: () => (
      <>
        <rect x="4.5" y="6.5" width="9" height="7" />
        <path d="M9 4v2.5" />
        <rect x="6.75" y="8.5" width="1.75" height="1.75" style={{ fill: white, stroke: "none" }} />
        <rect x="9.5" y="8.5" width="1.75" height="1.75" style={{ fill: white, stroke: "none" }} />
      </>
    ),
  },
  // Simulations: flask
  "security-simulations": {
    theme: "pink",
    draw: () => (
      <>
        <path d="M7 4h4M7.75 4v3.25L4.75 13.5h8.5l-3-6.25V4" />
        <path d="M6.25 11h5.5" />
      </>
    ),
  },
  // Connectors: plug
  plug: {
    theme: "purple",
    draw: () => (
      <>
        <path d="M7.25 4v2M10.75 4v2" />
        <path d="M5.5 6.25h7V8a3.5 3.5 0 0 1-7 0z" />
        <path d="M9 11.75V14" />
      </>
    ),
  },
} satisfies typeof glyphs)

// Plugin pages without their own symbol: a small four-square grid.
const fallback = {
  theme: "grey",
  draw: () => (
    <>
      <rect x="5" y="5" width="3" height="3" style={{ fill: white, stroke: "none" }} />
      <rect x="10" y="5" width="3" height="3" style={{ fill: white, stroke: "none" }} />
      <rect x="5" y="10" width="3" height="3" style={{ fill: white, stroke: "none" }} />
      <rect x="10" y="10" width="3" height="3" style={{ fill: white, stroke: "none" }} />
    </>
  ),
} as const

// Every menu icon is the colourless glyph: no tile, one size, following the text colour.
export function SettingsNavIcon(props: { name: ComponentProps<typeof Icon>["name"] }) {
  return <NavGlyph name={props.name} />
}

/**
 * Menu icons: the symbols without a tile, sized like the app's regular 18px icons. The colour is the surrounding text
 * colour, so the glyph follows muted, hover and the ink "current" row. Most symbols span about 10 grid units and are
 * scaled 1.2x; the ones drawn larger (scale: 1) already span about 12, so every symbol ends up the same visual size.
 * The stroke is divided by the scale so every icon has the same line weight.
 */
export function NavGlyph(props: { name: ComponentProps<typeof Icon>["name"]; size?: number }) {
  const glyph = () => glyphs[props.name] ?? fallback
  const scale = () => glyph().scale ?? 1.2
  const size = () => props.size ?? 18
  return (
    <svg
      data-component="nav-glyph"
      viewBox="0 0 18 18"
      width={size()}
      height={size()}
      aria-hidden="true"
      class="shrink-0"
      style={{ "--nav-icon-glyph": "currentColor" }}
    >
      <g
        fill="none"
        stroke="currentColor"
        stroke-width={1.25 / scale()}
        stroke-linecap="square"
        stroke-linejoin="miter"
        transform={`translate(9 9) scale(${scale()}) translate(-9 -9)`}
      >
        {glyph().draw()}
      </g>
    </svg>
  )
}
