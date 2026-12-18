import { readFileSync } from "node:fs"
import { resolve } from "node:path"
import { describe, expect, it } from "vitest"

const css = readFileSync(resolve(process.cwd(), "src/motion.css"), "utf8")

describe("motion.css", () => {
  it("defines the custom keyframes and utility classes", () => {
    expect(css).toMatch(/@keyframes text-shimmer/)
    expect(css).toMatch(/@keyframes progress-indeterminate/)
    expect(css).toMatch(/\.text-shimmer\s*{/)
    expect(css).toMatch(/\.progress-indeterminate\s*{/)
  })

  it("defines placeholder-sweep (1.8s sweep curve, infinite) and list-reveal (200ms settle)", () => {
    expect(css).toMatch(/@keyframes placeholder-sweep/)
    expect(css).toMatch(/@keyframes list-reveal/)
    expect(css).toMatch(/\.placeholder-sweep\s*{[^}]*1\.8s cubic-bezier\(0\.45, 0, 0\.55, 1\) infinite/)
    expect(css).toMatch(/\.list-reveal\s*{[^}]*200ms cubic-bezier\(0\.2, 0\.8, 0\.2, 1\)/)
  })
  it("disables the sweep and reveal animations under prefers-reduced-motion", () => {
    const m = css.match(/@media \(prefers-reduced-motion: reduce\)\s*{([\s\S]*)}\s*$/)
    expect(m![1]).toMatch(/\.placeholder-sweep[\s\S]*\.list-reveal\s*{\s*animation:\s*none/)
  })
  it("shortens animation and transition durations under prefers-reduced-motion", () => {
    const m = css.match(/@media \(prefers-reduced-motion: reduce\)\s*{([\s\S]*)}\s*$/)
    expect(m).not.toBeNull()
    expect(m![1]).toMatch(/animation-duration:\s*0\.01ms/)
    expect(m![1]).toMatch(/transition-duration:\s*0\.01ms/)
  })
})
