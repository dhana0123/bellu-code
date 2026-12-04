import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"
// Requirements 8.7, 8.9, 8.12, 8.13 (structural CSS checks for toggles and the timeline detail slider).
const read = (path: string) => readFileSync(join(import.meta.dir, path), "utf8").replace(/\/\*[\s\S]*?\*\//g, "")
/** Declaration bodies of every flat or nested rule whose selector contains `needle` (nested rules are flattened by brace depth). */
const bodies = (css: string, needle: string) => {
  const out: string[] = []
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) if (m[1]!.replace(/\s+/g, " ").includes(needle)) out.push(m[2]!)
  return out.join("\n")
}
const sw = read("switch/switch.css")
const checkbox = read("checkbox/checkbox.css")
const compact = read("checkbox/checkbox-compact.css")
const radio = read("radio/radio.css")
const slider = read("../../../app/src/settings/timeline-detail.css")
const landing = read("../../../app/src/landing-theme.css")
const px = (css: string, prop: string) => [...css.matchAll(new RegExp(`(?:^|[\\s;])${prop}:\\s*([\\d.]+)px`, "g"))].map((m) => Number(m[1]))

describe("state change timing (8.13, 8.15)", () => {
  for (const [name, css] of [["switch", sw], ["checkbox", checkbox], ["checkbox-compact", compact], ["radio", radio]] as const) {
    test(`${name} transitions are at most 150ms`, () => {
      const durations = [...css.matchAll(/transition:([^;]*);/g)].flatMap((m) => [...m[1]!.matchAll(/([\d.]+)(m?s)\b/g)])
      expect(durations.length).toBeGreaterThan(0)
      for (const d of durations) expect(Number(d[1]) * (d[2] === "s" ? 1000 : 1)).toBeLessThanOrEqual(150)
    })
    test(`${name} drops transitions under reduced motion`, () => {
      expect(css).toMatch(/@media \(prefers-reduced-motion: reduce\)[\s\S]*?transition: none/)
      expect(css).toMatch(/:root\[data-motion="reduce"\][\s\S]*?transition: none/)
    })
  }
})

describe("disabled state (8.12)", () => {
  test("switch, checkbox and radio use the disabled token", () => {
    expect(bodies(sw, `[data-disabled] [data-slot="switch-control"]`)).toContain("var(--brand-disabled-opacity)")
    expect(bodies(checkbox, `[data-disabled] [data-slot="checkbox-checkbox-control"]`)).toContain("var(--brand-disabled-opacity)")
    expect(bodies(radio, `:where([data-disabled]) [data-slot="radio-v2-item-control"]`)).toContain("var(--brand-disabled-opacity)")
  })
  test("hover feedback excludes disabled controls", () => {
    expect(sw).toMatch(/:hover:not\(\[data-disabled\]/)
    expect(checkbox).toMatch(/:hover:not\(\[data-disabled\]/)
    expect(radio).toMatch(/:where\(:not\(\[data-disabled\]/)
  })
})

/** Balanced-brace body of the first rule whose header equals `header` (handles nested CSS). */
const block = (css: string, header: string) => {
  const at = css.indexOf(`${header} {`)
  if (at < 0) return ""
  let depth = 0
  for (let i = css.indexOf("{", at); i < css.length; i++) {
    if (css[i] === "{") depth++
    if (css[i] === "}" && --depth === 0) return css.slice(css.indexOf("{", at) + 1, i)
  }
  return ""
}
/** The declarations of a block without its nested rules. */
const own = (body: string) => {
  let out = ""
  let depth = 0
  for (const ch of body) {
    if (ch === "{") depth++
    else if (ch === "}") depth--
    else if (depth === 0) out += ch
  }
  return out
}
const sliderRoot = block(slider, `[data-component="timeline-detail-control"]`)
const trackBlock = block(sliderRoot, `[data-slot="timeline-detail-track"]`)
const thumbs = ["&::-webkit-slider-thumb", "&::-moz-range-thumb"].map((h) => block(sliderRoot, h))

describe("slider shape in the settings scope (8.7, 8.9)", () => {
  test("landing theme squares the track, fill, markers, input and both knobs", () => {
    expect(bodies(landing, `[data-slot="timeline-detail-track"],`)).toMatch(/border-radius:\s*0\s*;/)
    expect(bodies(landing, `input[type="range"]::-webkit-slider-thumb`)).toMatch(/border-radius:\s*0/)
    expect(bodies(landing, `input[type="range"]::-moz-range-thumb`)).toMatch(/border-radius:\s*0/)
  })
  test("fill uses the accent colour", () => {
    expect(trackBlock).toContain("var(--v2-background-bg-accent)")
  })
})

// The shared stylesheet keeps the original thin design but with a square knob, square markers and no knob shadow.
const brandCss = read("../styles/brand.css")
describe("timeline-detail.css outside the settings scope", () => {
  test("track is at most 2px and the knob stays vertically centred on it", () => {
    expect(Math.max(...px(own(trackBlock), "height"))).toBeLessThanOrEqual(2)
    expect(Math.max(...px(own(block(sliderRoot, `input[type="range"]`)), "height"))).toBe(28)
    expect(own(trackBlock)).toMatch(/border-radius:\s*var\(--brand-radius\)/)
    for (const h of ["&::-webkit-slider-runnable-track", "&::-moz-range-track"])
      expect(Math.max(...px(block(sliderRoot, `input[type="range"]`) && block(block(sliderRoot, `input[type="range"]`), h), "height"))).toBeLessThanOrEqual(2)
  })
  test("knob uses the small brand radius and no box-shadow", () => {
    expect(brandCss).toMatch(/--brand-radius:\s*4px/)
    for (const thumb of thumbs) {
      expect(thumb).toMatch(/border-radius:\s*var\(--brand-radius\)/)
      expect(thumb).toMatch(/box-shadow:\s*none/)
      expect(thumb).not.toContain("elevation")
      expect(thumb).not.toContain("50%")
    }
  })
  test("step markers are square", () => {
    const marker = block(trackBlock, "span")
    expect(marker).toMatch(/border-radius:\s*var\(--brand-radius\)/)
    expect(marker).not.toMatch(/border-radius:\s*50%/)
  })
})
