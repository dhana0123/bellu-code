# UI parity measurements

Source: the old Bellu Code web app, run locally (Vite dev server on a free port, bellud on 4096), dark scheme, 1440×900, zoom 100%, Playwright with computed styles, side-tab layout. Values are written in our own words. Nothing was copied from the reference.

Legend: **M** = measured in the browser. **D** = taken from design.md (not re-measured; it needs an open session, hover or a narrower window).

## Window and shell

| Element | Property | Value | Src |
|---|---|---|---|
| Page | background / text / font / size | `rgb(8,8,8)` / `rgb(255,255,255)` / Inter / 13px | M |
| Nav_Sidebar | width | 240px (1px end hairline included) | M |
| Nav_Sidebar | background | canvas `rgb(8,8,8)` (same as page, not the paper colour) | M |
| Nav_Sidebar | end border | 1px, `rgba(244,244,242,0.10)` | M |
| Nav_Sidebar | padding top / end / bottom / start | 8 / 3 / 10 / 11px | M |
| Nav_Sidebar header | height, padding top / bottom, gap | 41px, 10 / 3px, 8px | M |
| Home row (current) | size | 189×28px, padding 0 8px, gap 8px, radius 4px | M |
| Home row (current) | text / background | `rgb(244,244,242)` / `rgb(39,42,38)` | M |
| Collapse toggle | size / radius / icon colour | 28×28px / 4px / `rgb(128,128,128)`, icon 18px | M |
| Nav rows | height / gap between rows | 28px / 3px | M |
| Nav rows | padding / gap / radius | 0 8px / 8px / 4px | M |
| Nav rows | text | 13px / 16px line, weight 440, `rgb(174,174,174)` | M |
| Nav rows | icon size | 18px | M |
| Nav rows | label x offset | 34px from row start | M |
| Nav row list | order | Home, Search sessions, Scanners, Findings, BOM, New session | M |
| Recent list (empty) | start y / spacer above | list starts 16px under the last row | M |
| Recent session card | height, padding, gaps, radius | 54px, 8px, 6px / 2px, 4px | D |
| Recent header | height | 24px | D |

## Projects_Rail (Home)

| Element | Property | Value | Src |
|---|---|---|---|
| Rail | width | 260px (1px end hairline included), full height (898px) | M |
| Rail | padding top / start | 16 / 16px | M |
| Rail | end border | 1px `rgba(255,255,255,0.08)` | M |
| Rail | gap between header, list, footer links | 16px | M |
| Rail header row | height / padding | 36px / 0 12px 0 6px | M |
| "Projects" | size / weight / colour | 13px / 530 / `rgb(174,174,174)`, line 24px | M |
| Project row (Add project) | size | 231×28px, padding 0 6px, gap 8px, radius 4px | M |
| Project row label | weight / colour | 440 / `rgb(174,174,174)` | M |
| Footer links (Settings, Help) | row | 28px, padding 0 6px, gap 8px, radius 4px, 4px between rows | M |
| Footer links block | top margin | 16px | M |
| Footer links | text | 13px, 440, `rgb(174,174,174)` | M |
| Row hover / selected tints | colour | white 6% / white 10% | D |

## Main_Column (Home)

| Element | Property | Value | Src |
|---|---|---|---|
| Main_Area | x range | 501px to 1440px | M |
| Main_Column | outer width / side padding | 720px max (source class set) / 32px; content 656px, centred at x 970 | M |
| Search field | size / radius | 656×36px / 4px | M |
| Search field | padding | 4px 8px 4px 12px, gap 8px | M |
| Search field | border / background | 1px `rgba(244,244,242,0.14)` / transparent | M |
| Search field | icon, placeholder, text | `rgb(128,128,128)`, `rgb(128,128,128)`, `rgb(250,250,250)` 13px | M |
| Search field | top offset | 49px from the window top (12px column padding + 36px) | M |
| "Recent sessions" row | height / padding start / background | 28px / 12px / `rgb(11,11,11)` | M |
| "Recent sessions" | text | 13px, 440, `rgb(174,174,174)` | M |
| Session list | gap between rows / top padding | 1px / 16px | M |
| Session row | size | 656×40px, padding 12px, gap 8px, radius 4px | M |
| Session row title | 13px, weight 530, `rgb(250,250,250)` | | M |
| Session row project name | 13px, weight 440, `rgb(174,174,174)` | | M |
| Label gap (title to project) | gap | 6px | M |
| Column bottom padding | | 64px | M |
| Project tile | size | 16px | D |
| New session button, empty state, load placeholders | | as in design.md | D |

## Not measured (from design.md)

Light scheme, colour hover states, floating panel radius/shadows, peek, collapse motion, Settings focus, mobile sheet, easing curves, shortcuts, Jump_Button.
