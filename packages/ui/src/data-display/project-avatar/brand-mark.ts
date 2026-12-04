// Bellu brand project mark, "isometric block" style (docs/branding): the 3D cube from the Bellu Code site's hero and
// download cards (bellu-code-website/src/main.js, downloadThemes). Light top, dark front face, coloured side. The
// colour is the project's colour. Green, blue, pink and purple are the site's own values; the others follow the same
// recipe (a light tint on top, a deep shade on the front, the base hue on the side).
export const BRAND_MARK_COLORS = {
  orange: { top: "#fed7aa", front: "#7c2d12", side: "#fb923c" },
  yellow: { top: "#fef08a", front: "#713f12", side: "#facc15" },
  cyan: { top: "#a5f3fc", front: "#164e63", side: "#22d3ee" },
  green: { top: "#9ff5bb", front: "#14532d", side: "#4ade80" },
  red: { top: "#fecaca", front: "#7f1d1d", side: "#f87171" },
  pink: { top: "#ffc6f0", front: "#831843", side: "#f28fd9" },
  blue: { top: "#b8d9ff", front: "#1e3a8a", side: "#60a5fa" },
  purple: { top: "#d4bfff", front: "#4c1d95", side: "#a78bfa" },
  gray: { top: "#eeeeee", front: "#262626", side: "#a3a3a3" },
} as const

export type BrandMarkColor = keyof typeof BRAND_MARK_COLORS

/** Cube faces on an 18 x 18 grid: top, front (left) and side (right). */
export const BRAND_MARK_FACES = {
  top: "9,1 16.5,5 9,9 1.5,5",
  front: "1.5,5 9,9 9,17.5 1.5,13.5",
  side: "9,9 16.5,5 16.5,13.5 9,17.5",
} as const
