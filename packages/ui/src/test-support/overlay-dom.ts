/**
 * Test-only DOM environment for tooltip and toast tests.
 *
 * Bun resolves `solid-js` to its server build unless run with `--conditions browser`, and the server build throws on
 * client-only APIs. This registers happy-dom and swaps solid-js's server build for its browser build, so the tests run
 * under a plain `bun test`. Import it first, then load components with dynamic `import()` so the swap applies to them.
 */
import { plugin } from "bun"
import { createRequire } from "node:module"
import { dirname, join } from "node:path"

const here = createRequire(import.meta.url)
// happy-dom is not a dependency of this package; session-ui and nav-menus declare it.
const sessionUi = createRequire(join(dirname(here.resolve("@bellucode/ui/package.json")), "../session-ui/package.json"))
// Typed locally: neither package is a dependency of @bellucode/ui, so their declarations are not visible here.
const { GlobalRegistrator } = sessionUi("@happy-dom/global-registrator") as { GlobalRegistrator: { register(): void } }

const root = dirname(here.resolve("solid-js/package.json"))
// Server file -> browser file. Bun's runtime does not call onResolve for bare specifiers, so swap the contents.
const browser: Record<string, string> = {
  "dist/server.js": "dist/solid.js",
  "web/dist/server.js": "web/dist/web.js",
  "store/dist/server.js": "store/dist/store.js",
}
const swaps = new Map(Object.entries(browser).map(([server, client]) => [join(root, server), join(root, client)]))

/**
 * True when an earlier test file in this process already loaded solid-js's server build, before the swap below was
 * installed. `bun test src` shares one module registry across files, so the swap cannot take effect; the DOM tests
 * then rerun their file in a fresh process with `runIsolated`.
 */
export const sharedRegistry = Object.keys(require.cache).some((path) => swaps.has(path))
export function runIsolated(file: string) {
  const run = Bun.spawnSync([process.execPath, "test", "--isolate", file], {
    cwd: dirname(here.resolve("@bellucode/ui/package.json")),
    stdout: "pipe",
    stderr: "pipe",
  })
  return { exitCode: run.exitCode, output: run.stderr.toString() + run.stdout.toString() }
}
if (!sharedRegistry && !("document" in globalThis)) GlobalRegistrator.register()

plugin({
  name: "solid-browser-build",
  setup(build) {
    build.onLoad({ filter: /solid-js\/(web\/|store\/)?dist\/server\.js$/ }, async (args) => {
      const client = swaps.get(args.path)
      if (!client) return undefined
      return { contents: await Bun.file(client).text(), loader: "js" }
    })
  },
})

export const settle = (ms = 0) => new Promise<void>((resolve) => setTimeout(resolve, ms))

const viteSolid = createRequire(here.resolve("vite-plugin-solid"))
let compiled = 0

/**
 * Imports a component compiled by Solid's own JSX compiler instead of the hyperscript runtime the package preload
 * uses. The hyperscript runtime turns every function-valued prop into a reactive getter, which breaks components
 * that pass a function as a prop value (the tooltip's `<Trigger as={adopt}>`), so those need the real compiler.
 * Relative and bare imports are rewritten to absolute paths so the module loads from a virtual specifier.
 */
export async function importCompiled<T>(file: string): Promise<T> {
  const babel = viteSolid("@babel/core") as {
    transformSync(code: string, options: Record<string, unknown>): { code?: string | null } | null
  }
  const preset = viteSolid("babel-preset-solid")
  // Babel parses the TypeScript and compiles the JSX; Bun then strips the remaining types.
  const jsx = babel.transformSync(await Bun.file(file).text(), {
    filename: file,
    babelrc: false,
    configFile: false,
    parserOpts: { plugins: ["typescript", "jsx"] },
    presets: [[preset, { generate: "dom", hydratable: false }]],
  })!.code!
  const out = new Bun.Transpiler({ loader: "ts", trimUnusedImports: true }).transformSync(jsx)
  const dir = dirname(file)
  const code = out.replace(/(from\s*|import\s*)(["'])([^"']+)\2/g, (_whole, lead: string, quote: string, spec: string) => {
    // Keep Bun's own resolution (solid-js's server path, whose contents the loader above swaps), so this module
    // shares one solid-js instance with Kobalte and the rest of the graph.
    return `${lead}${quote}${Bun.resolveSync(spec, dir)}${quote}`
  })
  const name = `compiled-solid:${file}#${compiled++}`
  plugin({
    name: `compiled-solid-${compiled}`,
    setup(build) {
      build.module(name, () => ({ contents: code, loader: "js" }))
    },
  })
  return (await import(name)) as T
}
