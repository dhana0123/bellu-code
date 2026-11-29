# Bellu Code branding

Branding rules for `packages/ui`. Brand tokens live in `packages/ui/src/styles/brand.css` and are resolved per theme by
`packages/ui/src/theme/v2/resolve.ts` (`BRAND_TOKEN_SPECS`). Components use `--brand-*` tokens only.

Sections: [Brand tokens](#brand-tokens) · [Theme behaviour](#theme-behaviour) · [Component groups](#component-groups) ·
[Icons](#icons) · [Legacy icon mapping](#legacy-icon-mapping) · [Procedures](#procedures)

## Brand tokens

Values are the `oc-2` theme, light and dark.

| Token | Meaning | Source `--v2-*` | `oc-2` light | `oc-2` dark |
| --- | --- | --- | --- | --- |
| `--brand-radius` | Corner radius for every surface and control. | none | `0px` | `0px` |
| `--brand-border-width` | Width of every border and hairline. | none | `1px` | `1px` |
| `--brand-border-color` | Default hairline border on surfaces and controls. | `--v2-border-border-base` | `rgba(10, 10, 10, 0.12)` | `rgba(244, 244, 242, 0.14)` |
| `--brand-border-color-strong` | Stronger border for hover and emphasis. | `--v2-border-border-strong` | `rgba(10, 10, 10, 0.4)` | `rgba(244, 244, 242, 0.4)` |
| `--brand-elevation` | Flat elevation: a 1px hairline ring, no blur. | none | `0 0 0 1px var(--brand-border-color)` | same |
| `--brand-hover-bg` | Background of a hovered row, item or control. | `--v2-overlay-simple-overlay-hover` | `#eef1ec` | `#1d1f1c` |
| `--brand-pressed-bg` | Background of a pressed control. | `--v2-overlay-simple-overlay-pressed` | `#e1e6df` | `#272a26` |
| `--brand-active-bg` | Background of the selected or active block. | `--v2-background-bg-contrast` | `#0a0a0a` | `#f4f4f2` |
| `--brand-active-text` | Text on the active block. | `--v2-text-text-contrast`, `--v2-background-bg-contrast` | `#ffffff` | `#0b0b0b` |
| `--brand-focus-ring` | Keyboard focus outline. | `--v2-border-border-focus` | `2px solid #ff4a23` | `2px solid #ff7f5e` |
| `--brand-disabled-opacity` | Opacity of a disabled control. | none | `0.5` | `0.5` |
| `--brand-disabled-bg` | Fill of a disabled field. | `--v2-text-text-base`, `--v2-background-bg-base` | `#f0f0f0` | `#1a1a1a` |
| `--brand-paper` | Surface background. | `--v2-background-bg-base` | `#ffffff` | `#0b0b0b` |
| `--brand-ink` | Primary ink for borders, filled marks and links. | `--v2-text-text-base` | `#0a0a0a` | `#f4f4f2` |
| `--brand-text` | Body text. | `--v2-text-text-base` | `#0a0a0a` | `#f4f4f2` |
| `--brand-text-muted` | Help text and secondary labels. | `--v2-text-text-muted`, `--v2-background-bg-base` | `#5c5c5c` | `#aeaeae` |
| `--brand-icon` | Default icon colour. | `--v2-icon-icon-muted`, `--v2-background-bg-base` | `#5c5c5c` | `#aeaeae` |
| `--brand-control-boundary` | Border that marks the edge of an input control. | `--v2-border-border-strong`, `--v2-background-bg-base` | `#0a0a0a` | `#f4f4f2` |
| `--brand-font-sans` | Interface font stack. | none | Inter, then system sans-serif | same |
| `--brand-font-mono` | Monospace font stack for keybinds, code and small labels. | none | IBM Plex Mono, then system monospace | same |
| `--brand-pastel-lilac` | Lilac accent fill (AI group). | `--v2-purple-600`, `--v2-background-bg-base` | `#e4dbf8` | `#3b3158` |
| `--brand-pastel-mint` | Mint accent fill (personal group, on states). | `--v2-green-600`, `--v2-background-bg-base` | `#d8f4de` | `#1f3d29` |
| `--brand-pastel-sky` | Sky accent fill (work group). | `--v2-blue-600`, `--v2-background-bg-base` | `#d3e4ff` | `#1e2c44` |
| `--brand-pastel-peach` | Peach accent fill. | `--v2-orange-600`, `--v2-background-bg-base` | `#ffe4c6` | `#3d2e1d` |
| `--brand-pastel-pink` | Pink accent fill (security group). | `--v2-pink-600`, `--v2-background-bg-base` | `#fbd3f2` | `#4a2340` |

## Theme behaviour

- **`oc-2` (Bellu Code):** uses the exact Brand_Palette above in light and dark.
- **Every other theme:** colours are derived from the theme's `--v2-*` tokens. Pastel accents are 22% of the theme hue
  (`--v2-purple-600`, `green`, `blue`, `orange`, `pink`) over 78% of `--v2-background-bg-base`.
- **Contrast fallbacks** (in `resolve.ts`):
  - `--brand-text-muted` uses `--v2-text-text-muted` if it reaches 4.5:1 on the base background, otherwise base text.
  - `--brand-icon` and `--brand-control-boundary` use their source if it reaches 3:1, otherwise base text.
  - `--brand-active-text` and `--brand-active-bg` swap to base background and base text if the contrast pair is under 4.5:1.
- **Missing source tokens:** if a source `--v2-*` key is missing, the resolver uses the `oc-2` value for that token.
- **Custom themes:** `packages/ui/src/theme/validate.ts` requires the palette entries `neutral`, `ink`, `primary`,
  `accent`, `success`, `warning`, `error`, `info`, `interactive` (seed-based variants need all except `ink` and
  `accent`). A theme missing any entry is rejected with a `ThemeRegistrationError` that names the missing entries.
  Accepted custom themes get brand tokens through the same derivation as other themes.

## Component groups

All groups share: radius `--brand-radius` (0px), border `--brand-border-width` (1px) in `--brand-border-color`,
no blur shadow (flat; `--brand-elevation` is a 1px hairline ring), hover `--brand-hover-bg`, pressed
`--brand-pressed-bg`, active `--brand-active-bg` with `--brand-active-text`, focus `--brand-focus-ring`, disabled
`--brand-disabled-opacity`. Hover rules sit inside `@media (hover: hover)`. Only differences are listed below.

### Dialogs
Surface `--brand-paper`, 1px `--brand-border-color` border, `box-shadow: none`, radius `--brand-radius`. Title uses
`--brand-text`, description `--brand-text-muted`. Close button: `--brand-icon`, hover `--brand-hover-bg`, focus `--brand-focus-ring`.

### Menus, selects and popovers
Surface with `--brand-elevation` (hairline ring) and 1px `--brand-border-color`. Highlighted item: `--brand-active-bg`
with `--brand-active-text`. Hover `--brand-hover-bg`. Disabled items use `--brand-disabled-opacity`. Focus `--brand-focus-ring`.
Popover accent fills use `--brand-pastel-*`.

### Tooltips, hover cards and toasts
Tooltip: ink block (`--brand-active-bg`, `--brand-active-text`), 1px border mixed from the two, no shadow.
Hover card: `--brand-paper`, 1px `--brand-border-color`, no shadow. Toast: 1px `--brand-border-color`, 4px accent bar on the
inline start edge, no shadow, focus `--brand-focus-ring`.

### Inputs and composer
1px `--brand-border-color` border, background `--brand-paper`, radius `--brand-radius`. Hover border `--brand-border-color-strong`.
Focus border `--brand-ink` plus focus ring. Disabled: `--brand-disabled-bg` and `--brand-disabled-opacity`. Error border uses the
theme danger state token.

### Buttons and icon buttons
Flat, 0px radius, 1px border, font `--brand-font-sans`. Primary: `--brand-ink` background, `--brand-paper` text. Secondary:
`--brand-paper` background, `--brand-border-color` border. Ghost: transparent, hover `--brand-hover-bg`, pressed
`--brand-pressed-bg`. Icon buttons have a hit area of at least 24x24, icon colour `--brand-icon`, active state
`--brand-active-bg` with `--brand-active-text`, disabled `--brand-disabled-opacity`.

### Switches, checkboxes, radios and slider
Square, 0px radius, 1px `--brand-ink` border on `--brand-paper`. On state fills with `--brand-ink` (checkbox) or
`--brand-pastel-mint` (switch track). Hover `--brand-hover-bg`. Labels `--brand-text`, descriptions `--brand-text-muted`.
Focus `--brand-focus-ring`. Disabled `--brand-disabled-opacity`. Error border uses the theme danger state token.

### Tabs and titlebar
Selected tab: `--brand-active-bg` with `--brand-active-text`. Unselected: `--brand-text-muted`, hover `--brand-hover-bg`.
1px `--brand-border-color` dividers, 0px radius, no shadow, focus `--brand-focus-ring`, disabled `--brand-disabled-opacity`.

### Badges
0px radius, ink text `--brand-ink`, fill from `--brand-pastel-lilac|mint|sky|peach|pink`. No shadow. Not interactive.

### Keybind chips
0px radius, 1px inset hairline `--brand-border-color-strong`, font `--brand-font-mono`. On ink backgrounds (tooltips) the
border and text use `--brand-active-text`.

### Lists, rows, panels and terminal
Rows: hover `--brand-hover-bg`, pressed `--brand-pressed-bg`, selected `--brand-active-bg` with `--brand-active-text`. Dividers
1px `--brand-border-color`. Panels are flat with a 1px border and 0px radius. Terminal surfaces use `--brand-paper`,
`--brand-text` and `--brand-font-mono`.

### Session view
Message and tool blocks follow the panel rule: `--brand-paper`, 1px `--brand-border-color`, 0px radius, no shadow. Text
`--brand-text`, secondary text `--brand-text-muted`, code `--brand-font-mono`. Focus `--brand-focus-ring`.

### Help text and links
Help text: `--brand-text-muted`, weight 400, no case change, no fill, border or shadow. Links: `--brand-ink` with a 1px
underline, hover colour `--v2-text-text-accent`, focus `--brand-focus-ring`. Labels and section titles have no fill, weight 400.

### Empty, error and loading states
Flat blocks with 0px radius, text `--brand-text`, details `--brand-text-muted`, titles in `--brand-font-sans` and code in
`--brand-font-mono`. Spinners and progress use `--brand-ink`. Animations stop under `prefers-reduced-motion`.

## Icon styles and group colours

`icon-styles.svg` shows the three icon styles drawn from the Bellu brand (the logo and the website's isometric cubes
and black tags). Each icon is shown large and at its real 18px size.

## Chosen styles

| Where | Style | Look |
| --- | --- | --- |
| Settings sidebar | **A · Logo style** | Pastel square with a solid black symbol, built like the logo (coloured square, black marks). |
| Project icons | **B · Isometric block** | The website's 3D cube: light top, dark front face, coloured side. |

Style **C · Ink stamp** (black square, white symbol, colour bar) is not used.

## Colours

Group colours come from the website's download cards (`bellu-code-website/src/main.js`, `downloadThemes`):

| Group | Square (A) | Cube top / front / side (B) |
| --- | --- | --- |
| Security | `#fbd3f2` | `#ffc6f0` / `#831843` / `#f28fd9` |
| AI | `#d9c6ff` | `#d4bfff` / `#4c1d95` / `#a78bfa` |
| Work | `#cfe3ff` | `#b8d9ff` / `#1e3a8a` / `#60a5fa` |
| Personal | `#b9f3c4` | `#9ff5bb` / `#14532d` / `#4ade80` |
| System | `#e5e5e5` | `#eeeeee` / `#262626` / `#a3a3a3` |

Symbols are drawn on an 18px grid with 1.25px strokes, square caps and mitred joins. The logo's orange `#FF4A23` is
kept for the logo only.

## Icons

- Brand icons are drawn in `packages/ui/src/icons/brand-icons.ts` on an 18px grid (`viewBox 0 0 18 18`), with 1.25px
  strokes, square caps, mitred joins and colour from `currentColor`.
- **Logo style** is for navigation and category icons: black symbol (`currentColor`) on a pastel square drawn by the consumer.
  All 173 migrated icons use it (`brandIconStyles`).
- **Isometric block** is for project icons: a 3D cube with light top, dark front and coloured side
  (`packages/ui/src/data-display/project-avatar/brand-mark.ts`).
- Icons resolve through `packages/ui/src/icons/icon-migration-list.json`. An icon uses its brand version only when the
  list marks it `migrated`. The icon audit test (`packages/ui/src/icons/icon-audit.test.ts`) keeps the list, the
  icons in sync.
- Third-party logos are excluded and keep their original artwork.

## Legacy icon mapping

Generated from `icon-migration-list.json`: 173 migrated, 15 excluded, 0 pending.

### Migrated
| Legacy icon | Brand icon | Style |
| --- | --- | --- |
| `align-right` | `align-right` | Logo |
| `appearance` | `appearance` | Logo |
| `archive` | `archive` | Logo |
| `arrow-down-to-line` | `arrow-down-to-line` | Logo |
| `arrow-left` | `arrow-left` | Logo |
| `arrow-right` | `arrow-right` | Logo |
| `arrow-undo-down` | `arrow-undo-down` | Logo |
| `arrow-up` | `arrow-up` | Logo |
| `arrow-up-right` | `arrow-up-right` | Logo |
| `brain` | `brain` | Logo |
| `branch` | `branch` | Logo |
| `branch-out` | `branch-out` | Logo |
| `bubble-5` | `bubble-5` | Logo |
| `bullet-list` | `bullet-list` | Logo |
| `check` | `check` | Logo |
| `check-small` | `check-small` | Logo |
| `checklist` | `checklist` | Logo |
| `chevron-double-right` | `chevron-double-right` | Logo |
| `chevron-down` | `chevron-down` | Logo |
| `chevron-grabber-vertical` | `chevron-grabber-vertical` | Logo |
| `chevron-left` | `chevron-left` | Logo |
| `chevron-right` | `chevron-right` | Logo |
| `circle-ban-sign` | `circle-ban-sign` | Logo |
| `circle-check` | `circle-check` | Logo |
| `circle-exclamation` | `circle-exclamation` | Logo |
| `circle-x` | `circle-x` | Logo |
| `circle-xmark` | `circle-xmark` | Logo |
| `close` | `close` | Logo |
| `close-small` | `close-small` | Logo |
| `cloud-upload` | `cloud-upload` | Logo |
| `code` | `code` | Logo |
| `code-lines` | `code-lines` | Logo |
| `code-slash` | `code-slash` | Logo |
| `collapse` | `collapse` | Logo |
| `comment` | `comment` | Logo |
| `console` | `console` | Logo |
| `copy` | `copy` | Logo |
| `cube` | `cube` | Logo |
| `dash` | `dash` | Logo |
| `dot-grid` | `dot-grid` | Logo |
| `download` | `download` | Logo |
| `edit` | `edit` | Logo |
| `edit-small-2` | `edit-small-2` | Logo |
| `enter` | `enter` | Logo |
| `expand` | `expand` | Logo |
| `extensions` | `extensions` | Logo |
| `eye` | `eye` | Logo |
| `file-document` | `file-document` | Logo |
| `file-tree` | `file-tree` | Logo |
| `file-tree-active` | `file-tree-active` | Logo |
| `filetree` | `filetree` | Logo |
| `fill-triangle-down` | `fill-triangle-down` | Logo |
| `flask` | `flask` | Logo |
| `folder` | `folder` | Logo |
| `folder-add-left` | `folder-add-left` | Logo |
| `fork` | `fork` | Logo |
| `glasses` | `glasses` | Logo |
| `globe` | `globe` | Logo |
| `graduation-cap` | `graduation-cap` | Logo |
| `grid-plus` | `grid-plus` | Logo |
| `help` | `help` | Logo |
| `info` | `info` | Logo |
| `keyboard` | `keyboard` | Logo |
| `layout-bottom` | `layout-bottom` | Logo |
| `layout-bottom-full` | `layout-bottom-full` | Logo |
| `layout-bottom-partial` | `layout-bottom-partial` | Logo |
| `layout-left` | `layout-left` | Logo |
| `layout-left-full` | `layout-left-full` | Logo |
| `layout-left-partial` | `layout-left-partial` | Logo |
| `layout-right` | `layout-right` | Logo |
| `layout-right-full` | `layout-right-full` | Logo |
| `layout-right-partial` | `layout-right-partial` | Logo |
| `link` | `link` | Logo |
| `lock` | `lock` | Logo |
| `magnifying-glass` | `magnifying-glass` | Logo |
| `magnifying-glass-menu` | `magnifying-glass-menu` | Logo |
| `mcp` | `mcp` | Logo |
| `menu` | `menu` | Logo |
| `minus` | `minus` | Logo |
| `models` | `models` | Logo |
| `monitor` | `monitor` | Logo |
| `new-session` | `new-session` | Logo |
| `new-session-active` | `new-session-active` | Logo |
| `notifications` | `notifications` | Logo |
| `open-file` | `open-file` | Logo |
| `outline-arrow-left` | `outline-arrow-left` | Logo |
| `outline-arrow-right` | `outline-arrow-right` | Logo |
| `outline-arrow-to-corner-top-right` | `outline-arrow-to-corner-top-right` | Logo |
| `outline-arrow-up-right` | `outline-arrow-up-right` | Logo |
| `outline-audio` | `outline-audio` | Logo |
| `outline-brain` | `outline-brain` | Logo |
| `outline-browser-annotate` | `outline-browser-annotate` | Logo |
| `outline-chevron-down` | `outline-chevron-down` | Logo |
| `outline-chevron-right` | `outline-chevron-right` | Logo |
| `outline-code-brackets` | `outline-code-brackets` | Logo |
| `outline-console` | `outline-console` | Logo |
| `outline-cookie` | `outline-cookie` | Logo |
| `outline-copy` | `outline-copy` | Logo |
| `outline-dots` | `outline-dots` | Logo |
| `outline-expand` | `outline-expand` | Logo |
| `outline-eye` | `outline-eye` | Logo |
| `outline-eye-slash` | `outline-eye-slash` | Logo |
| `outline-globe` | `outline-globe` | Logo |
| `outline-globe-plus` | `outline-globe-plus` | Logo |
| `outline-hexagonal-warning` | `outline-hexagonal-warning` | Logo |
| `outline-list-changelog` | `outline-list-changelog` | Logo |
| `outline-magnifier-minus` | `outline-magnifier-minus` | Logo |
| `outline-magnifier-plus` | `outline-magnifier-plus` | Logo |
| `outline-pair` | `outline-pair` | Logo |
| `outline-photo` | `outline-photo` | Logo |
| `outline-quote` | `outline-quote` | Logo |
| `outline-reset` | `outline-reset` | Logo |
| `outline-rotate-clockwise` | `outline-rotate-clockwise` | Logo |
| `outline-share` | `outline-share` | Logo |
| `outline-sliders` | `outline-sliders` | Logo |
| `outline-square-arrow` | `outline-square-arrow` | Logo |
| `outline-steer` | `outline-steer` | Logo |
| `outline-text` | `outline-text` | Logo |
| `outline-trash` | `outline-trash` | Logo |
| `outline-undo` | `outline-undo` | Logo |
| `outline-video` | `outline-video` | Logo |
| `outline-wave-audio` | `outline-wave-audio` | Logo |
| `outline-worktree` | `outline-worktree` | Logo |
| `outline-xmark` | `outline-xmark` | Logo |
| `pencil-line` | `pencil-line` | Logo |
| `photo` | `photo` | Logo |
| `plug` | `plug` | Logo |
| `plus` | `plus` | Logo |
| `plus-small` | `plus-small` | Logo |
| `post-skill` | `post-skill` | Logo |
| `prompt` | `prompt` | Logo |
| `providers` | `providers` | Logo |
| `refresh` | `refresh` | Logo |
| `reset` | `reset` | Logo |
| `review` | `review` | Logo |
| `review-active` | `review-active` | Logo |
| `security-agents` | `security-agents` | Logo |
| `security-dashboard` | `security-dashboard` | Logo |
| `security-findings` | `security-findings` | Logo |
| `security-graph` | `security-graph` | Logo |
| `security-issues` | `security-issues` | Logo |
| `security-sbom` | `security-sbom` | Logo |
| `security-scanners` | `security-scanners` | Logo |
| `security-simulations` | `security-simulations` | Logo |
| `security-threat` | `security-threat` | Logo |
| `select-element` | `select-element` | Logo |
| `selector` | `selector` | Logo |
| `server` | `server` | Logo |
| `settings-gear` | `settings-gear` | Logo |
| `share` | `share` | Logo |
| `shield` | `shield` | Logo |
| `sidebar` | `sidebar` | Logo |
| `sidebar-active` | `sidebar-active` | Logo |
| `sliders` | `sliders` | Logo |
| `speech-bubble` | `speech-bubble` | Logo |
| `split` | `split` | Logo |
| `square-arrow-top-right` | `square-arrow-top-right` | Logo |
| `status` | `status` | Logo |
| `status-active` | `status-active` | Logo |
| `stop` | `stop` | Logo |
| `task` | `task` | Logo |
| `terminal` | `terminal` | Logo |
| `terminal-active` | `terminal-active` | Logo |
| `trash` | `trash` | Logo |
| `unified` | `unified` | Logo |
| `warning` | `warning` | Logo |
| `waveform` | `waveform` | Logo |
| `window-analytics` | `window-analytics` | Logo |
| `window-cursor` | `window-cursor` | Logo |
| `workspace` | `workspace` | Logo |
| `workspace-isolated` | `workspace-isolated` | Logo |
| `workspace-new` | `workspace-new` | Logo |
| `xmark-small` | `xmark-small` | Logo |

### Excluded (third-party logos)
| Excluded icon | Reason |
| --- | --- |
| `discord` | Third-party logo |
| `github` | Third-party logo |
| `connector:aws` | Third-party logo (connector-logos.ts) |
| `connector:azure` | Third-party logo (connector-logos.ts) |
| `connector:bitbucket` | Third-party logo (connector-logos.ts) |
| `connector:cloudflare` | Third-party logo (connector-logos.ts) |
| `connector:github` | Third-party logo (connector-logos.ts) |
| `connector:gitlab` | Third-party logo (connector-logos.ts) |
| `connector:google-cloud` | Third-party logo (connector-logos.ts) |
| `connector:kubernetes` | Third-party logo (connector-logos.ts) |
| `connector:mongodb` | Third-party logo (connector-logos.ts) |
| `connector:railway` | Third-party logo (connector-logos.ts) |
| `connector:render` | Third-party logo (connector-logos.ts) |
| `connector:sentry` | Third-party logo (connector-logos.ts) |
| `connector:supabase` | Third-party logo (connector-logos.ts) |

### Pending
None.

## Procedures

### Add a Shared_Component
1. Style it with `--brand-*` tokens only. No literal radius, colour or shadow. Use `--brand-radius`, `--brand-border-width`,
   `--brand-border-color`, `--brand-paper`, `--brand-text` and the state tokens from the table above.
2. Put hover rules inside `@media (hover: hover)`, using `--brand-hover-bg`. Add pressed, active, focus (`--brand-focus-ring`)
   and disabled (`--brand-disabled-opacity`) states.
3. Add a `prefers-reduced-motion` rule that removes transitions and animations.
4. Check the component in light and dark under `oc-2` and under at least one other theme.
5. Add a section for the component group in this document if it is a new group.
6. Run `bun run typecheck` and the existing contrast, radius and icon tests in `packages/ui`.

### Add an icon
1. Draw it in `packages/ui/src/icons/brand-icons.ts` on the 18px grid with 1.25px strokes, square caps, mitred joins and
   `currentColor`. Use Logo style for navigation or category icons.
2. Add its name to `brandIconStyles`.
3. Add an entry to `icon-migration-list.json` with `status: "migrated"`, `legacyIcon` and `brandIcon`.
4. Add a row to the Legacy icon mapping table above (this table is generated from the list).
5. Run the icon audit test (`icon-audit.test.ts`) and the typecheck.
