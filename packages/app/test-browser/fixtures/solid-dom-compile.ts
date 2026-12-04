import { createRequire } from "node:module"
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import path from "node:path"

// The shared test preload compiles JSX to Solid's hyperscript runtime, which evaluates children before their parent
// runs. A component that provides context (DialogProvider, Kobalte's Dialog) then renders its children outside that
// context. This compiles the given source files with Solid's DOM compiler, as the app build does, into a temporary
// directory with every import rewritten to an absolute path. Babel is reached through vite-plugin-solid, which the app
// already depends on.
const viaVite = createRequire(Bun.resolveSync("vite-plugin-solid", import.meta.dir))
const babel = viaVite("@babel/core") as {
  transformSync: (code: string, options: object) => { code?: string | null } | null
}
const solidPreset = viaVite("babel-preset-solid")
const tsPreset = viaVite("@babel/preset-typescript")

const CSS_IMPORT = /^import\s*["'][^"']+\.css["'];?$/gm
const IMPORT = /(\bfrom\s*|\bimport\s*\(?\s*)(["'])([^"']+)\2/g

/**
 * Compiles `files` (absolute paths) and returns the compiled path of each. Imports between the listed files point at
 * their compiled copies, so they share one module instance; every other import resolves to the original module.
 */
export function compileWithSolidDom(files: string[]) {
  const dir = mkdtempSync(path.join(tmpdir(), "solid-dom-"))
  const out = new Map(files.map((file, index) => [file, path.join(dir, `${index}-${path.basename(file)}.js`)]))

  for (const [file, target] of out) {
    const code =
      babel.transformSync(readFileSync(file, "utf8"), {
        filename: file,
        babelrc: false,
        configFile: false,
        presets: [
          [solidPreset, { generate: "dom", hydratable: false }],
          [tsPreset, { isTSX: true, allExtensions: true }],
        ],
      })?.code ?? ""

    // Styles do not affect the behaviour under test, and happy-dom does not lay them out.
    const rewritten = code.replace(CSS_IMPORT, "").replace(IMPORT, (_match, prefix: string, quote: string, specifier: string) => {
      const resolved = Bun.resolveSync(specifier, path.dirname(file))
      return `${prefix}${quote}${out.get(resolved) ?? resolved}${quote}`
    })
    writeFileSync(target, rewritten)
  }

  return (file: string) => out.get(file)!
}
