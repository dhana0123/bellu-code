// Fixture generator for the terminal UI parity tests (spec bellu-code-tui, task 17.1).
//
// Imports the real web modules and writes JSON into internal/tui/fixtures/ at the repository root:
//   theme-resolved.json         resolved theme tokens, light and dark
//   tool-labels.json            inline-row labels for the 19 registered tools (plus one unregistered) in every status
//   tool-registry.json          keys of the web tool renderer registry
//   navigation.json             navigation destinations in order
//   settings-pages.json         settings page ids and labels in order
//   highlight-languages.json    languages the web highlighter loads, and its aliases
//   <session>.rows.json         timeline row types ([{kind,id}]) for each sessions/<session>.json input
//
// Usage (from web/):  pnpm --filter @bellucode/app run tui-fixtures
//        check only:  pnpm --filter @bellucode/app run tui-fixtures -- --check   (exit 1 on drift)
//
// How the web modules are loaded: the logic modules are plain TypeScript, but nav.tsx, registry.ts and
// settings/shell.tsx are Solid components that import the UI package, which Node cannot load directly.
// The script starts a Vite server in SSR mode (Vite and vite-plugin-solid are already dev dependencies of this
// package) and loads them with ssrLoadModule. No test runner and no browser are involved, and no web logic is copied.
//
// Theme: the web has no TypeScript theme resolver. Its theme is data, web/packages/ui/src/brand/themes/bellu.json
// (the same file the TUI embeds). The minimal shim below merges the three sections, follows var(--x) chains and
// composites alpha over `surface-base`, as the design specifies. Values that are not colors (shadows, relative
// colors) are skipped unless a palette or overrides entry uses them, which is an error.
// @ts-expect-error jsdom ships no types and @types/jsdom is not a dependency; this is a dev-only script.
import { JSDOM } from "jsdom";
import { createServer } from "vite";
import solid from "vite-plugin-solid";
import { mkdirSync, readFileSync, readdirSync, writeFileSync, existsSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const appRoot = resolve(here, "..");
const repoRoot = resolve(appRoot, "../../..");
const outDir = join(repoRoot, "internal/tui/fixtures");
const sessionsDir = join(outDir, "sessions");
const themeFile = join(repoRoot, "web/packages/ui/src/brand/themes/bellu.json");
const check = process.argv.includes("--check");

type Json = unknown;
const outputs = new Map<string, string>();
function emit(name: string, value: Json) {
  outputs.set(name, JSON.stringify(value, null, 2) + "\n");
}
const sortKeys = <T,>(o: Record<string, T>): Record<string, T> =>
  Object.fromEntries(Object.keys(o).sort().map((k) => [k, o[k]!]));

// ---- theme (shim) -------------------------------------------------------------------------------------------

type RGBA = { r: number; g: number; b: number; a: number };
class NotColor extends Error {}

function parseColor(raw: string): RGBA {
  const s = raw.trim();
  let m = /^#([0-9a-fA-F]{3,8})$/.exec(s);
  if (m) {
    let h = m[1]!;
    if (h.length === 3) h = [...h].map((c) => c + c).join("");
    if (h.length === 6) h += "ff";
    if (h.length !== 8) throw new NotColor(`bad hex ${s}`);
    const n = (i: number) => parseInt(h.slice(i, i + 2), 16);
    return { r: n(0), g: n(2), b: n(4), a: n(6) };
  }
  m = /^rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*(?:,\s*([\d.]+)\s*)?\)$/.exec(s);
  if (m) return { r: +m[1]!, g: +m[2]!, b: +m[3]!, a: m[4] === undefined ? 255 : Math.round(parseFloat(m[4]) * 255) };
  throw new NotColor(`not a color: ${s}`);
}
const composite = (fg: RGBA, bg: RGBA): RGBA => {
  if (fg.a === 255) return fg;
  const mix = (f: number, b: number) => Math.floor((f * fg.a + b * (255 - fg.a) + 127) / 255);
  return { r: mix(fg.r, bg.r), g: mix(fg.g, bg.g), b: mix(fg.b, bg.b), a: 255 };
};
const hex = (c: RGBA) => "#" + [c.r, c.g, c.b].map((v) => v.toString(16).padStart(2, "0")).join("");

function resolveMode(mode: { palette: Record<string, string>; overrides: Record<string, string>; v2Overrides: Record<string, string> }) {
  const merged: Record<string, string> = { ...mode.v2Overrides, ...mode.palette, ...mode.overrides };
  const cache = new Map<string, RGBA>();
  const resolve1 = (name: string, stack: string[]): RGBA => {
    const hit = cache.get(name);
    if (hit) return hit;
    if (stack.includes(name)) throw new Error(`theme reference cycle ${[...stack, name].join(" -> ")}`);
    const raw = merged[name];
    if (raw === undefined) throw new NotColor(`missing token ${name}`);
    const ref = /^var\(--([^)]+)\)$/.exec(raw.trim());
    const c = ref ? resolve1(ref[1]!.trim(), [...stack, name]) : parseColor(raw);
    cache.set(name, c);
    return c;
  };
  const all = new Map<string, RGBA>();
  for (const name of Object.keys(merged).sort()) {
    try {
      all.set(name, resolve1(name, []));
    } catch (e) {
      const strict = name in mode.palette || name in mode.overrides;
      if (e instanceof NotColor && !strict) continue;
      throw e;
    }
  }
  const base = all.get("surface-base");
  const bg = base ? composite(base, { r: 0, g: 0, b: 0, a: 255 }) : { r: 0, g: 0, b: 0, a: 255 };
  const out: Record<string, string> = {};
  for (const [name, c] of all) out[name] = hex(composite(c, bg));
  return sortKeys(out);
}

const theme = JSON.parse(readFileSync(themeFile, "utf8"));
emit("theme-resolved.json", {
  source: "web/packages/ui/src/brand/themes/bellu.json",
  composite: "alpha is composited over the mode's surface-base; channel = floor((fg*a + bg*(255-a) + 127) / 255)",
  light: resolveMode(theme.light),
  dark: resolveMode(theme.dark),
});

// ---- real web modules ---------------------------------------------------------------------------------------

// The component modules touch `window` and friends at import time (never rendered), so provide a DOM.
const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost/" });
for (const key of ["window", "document", "navigator", "localStorage", "sessionStorage", "HTMLElement", "Element", "Node", "Event", "CustomEvent", "MutationObserver", "getComputedStyle"]) {
  if (!(key in globalThis) || key === "navigator") Object.defineProperty(globalThis, key, { value: (dom.window as any)[key], configurable: true, writable: true });
}
(globalThis as any).matchMedia ??= () => ({ matches: false, addEventListener() {}, removeEventListener() {} });
(globalThis as any).ResizeObserver ??= class { observe() {} unobserve() {} disconnect() {} };

const server = await createServer({
  root: appRoot,
  configFile: false,
  appType: "custom",
  logLevel: "error",
  plugins: [solid()],
  // Same conditions as the app build: Solid's client build, so component modules load without a server renderer.
  resolve: { alias: { "@": join(appRoot, "src") }, conditions: ["development", "browser"] },
  server: { middlewareMode: true, hmr: false, watch: null },
  ssr: { noExternal: true, resolve: { conditions: ["development", "browser"], externalConditions: ["development", "browser"] } },
});

try {
  const load = (p: string) => server.ssrLoadModule(join(appRoot, "src", p)) as Promise<any>;
  const [rows, fmt, registry, nav, settings, hl] = await Promise.all([
    load("session/logic/rows.ts"),
    load("session/tools/tool-format.ts"),
    load("session/tools/registry.ts"),
    load("shell/nav.tsx"),
    load("settings/shell.tsx"),
    load("session/markdown/highlight.ts"),
  ]);

  // Tool labels: every registered tool name, each status, with a complete and an empty input.
  const TOOLS = ["read", "write", "edit", "patch", "shell", "subagent", "task", "artifact", "codemode", "list", "glob", "grep", "webfetch", "websearch", "worktree", "schedule", "skill", "question", "todo"];
  const STATUSES = ["pending", "running", "completed", "error", "awaiting_permission"];
  const FULL: Record<string, Record<string, unknown>> = {
    read: { filePath: "src/a.go", offset: 5, limit: 3 },
    write: { filePath: "src/b.go", content: "x" },
    edit: { filePath: "src/c.go", oldString: "a", newString: "b" },
    patch: { path: "src/d.go" },
    shell: { command: "ls -la" },
    subagent: { description: "Find usages", agent: "explore", model: "m1" },
    task: { description: "Find usages", subagent_type: "general" },
    artifact: { name: "report", path: "out/report.md" },
    codemode: { code: "1+1" },
    list: { path: "src" },
    glob: { pattern: "*.go", path: "src" },
    grep: { pattern: "TODO", path: "src" },
    webfetch: { url: "https://example.com" },
    websearch: { query: "bellu" },
    worktree: { action: "create", name: "wt" },
    schedule: { action: "list" },
    skill: { name: "review" },
    question: { questions: [{ question: "Proceed?" }] },
    todo: { todos: [{ content: "a", status: "pending" }] },
    mystery: { alpha: "x", n: 2, flag: true },
  };
  const labels: unknown[] = [];
  for (const tool of [...TOOLS, "mystery"]) {
    for (const status of STATUSES) {
      for (const [variant, input] of [["full", FULL[tool]!], ["empty", {}]] as const) {
        const view = { kind: "tool", id: "x", tool, status, input: JSON.stringify(input), ...(status === "error" ? { error: "boom" } : {}) };
        const row = fmt.inlineRow(view);
        labels.push({
          tool,
          status,
          variant,
          input,
          icon: row.icon,
          text: row.text,
          pending: row.pending,
          spinner: row.spinner,
          tone: row.tone,
          header: fmt.headerFor(view) ?? null,
          path: ((rec) => (typeof rec.filePath === "string" ? rec.filePath : typeof rec.path === "string" ? rec.path : ""))(input as Record<string, unknown>),
        });
      }
    }
  }
  emit("tool-labels.json", { tools: TOOLS, statuses: STATUSES, unregistered: "mystery", labels });
  emit("tool-registry.json", { keys: Object.keys(registry.TOOL_RENDERERS).sort() });

  emit("navigation.json", {
    destinations: [...nav.NAV_ITEMS, ...nav.SECURITY_NAV_ITEMS, nav.SETTINGS_NAV_ITEM].map((i: any) => ({ path: i.path, label: i.label })),
  });
  emit("settings-pages.json", { pages: settings.SETTINGS_PAGES.map((p: any) => ({ id: p.id, label: p.label })) });
  emit("highlight-languages.json", { languages: [...hl.HIGHLIGHT_LANGUAGES], aliases: sortKeys({ ...hl.HIGHLIGHT_ALIASES }) });

  // Row types per fixture session.
  for (const file of readdirSync(sessionsDir).filter((f) => f.endsWith(".json")).sort()) {
    const s = JSON.parse(readFileSync(join(sessionsDir, file), "utf8"));
    const ctx = { openCallIds: new Set<string>(s.openCallIds ?? []) };
    const out: { kind: string; id: string }[] = [];
    for (const turn of rows.turnsOf(s.messages)) {
      if (turn.kind !== "assistant") continue;
      for (const row of rows.turnRows(turn.messages, s.parts, s.options, ctx)) out.push({ kind: row.kind, id: rows.rowKey(row) });
    }
    emit(`${file.replace(/\.json$/, "")}.rows.json`, out);
  }
} finally {
  await server.close();
}

// ---- write or check -----------------------------------------------------------------------------------------

if (check) {
  const drift = [...outputs].filter(([n, c]) => !existsSync(join(outDir, n)) || readFileSync(join(outDir, n), "utf8") !== c).map(([n]) => n);
  if (drift.length) {
    console.error(`tui-fixtures: drift in ${drift.join(", ")}`);
    process.exit(1);
  }
  console.log(`tui-fixtures: ${outputs.size} files up to date`);
} else {
  mkdirSync(outDir, { recursive: true });
  for (const [n, c] of outputs) writeFileSync(join(outDir, n), c);
  console.log(`tui-fixtures: wrote ${outputs.size} files to ${outDir}`);
}
// jsdom and Vite leave handles open; everything is written, so exit explicitly.
process.exit(0);
