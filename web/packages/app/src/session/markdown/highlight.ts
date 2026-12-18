import type { HighlighterCore } from "shiki/core";

type Grammar = () => Promise<{ default: unknown }>;

/** Languages that can be highlighted; each grammar is its own lazily loaded chunk. */
const GRAMMARS: Record<string, Grammar> = {
  typescript: () => import("shiki/langs/typescript.mjs"),
  tsx: () => import("shiki/langs/tsx.mjs"),
  javascript: () => import("shiki/langs/javascript.mjs"),
  jsx: () => import("shiki/langs/jsx.mjs"),
  json: () => import("shiki/langs/json.mjs"),
  go: () => import("shiki/langs/go.mjs"),
  python: () => import("shiki/langs/python.mjs"),
  rust: () => import("shiki/langs/rust.mjs"),
  bash: () => import("shiki/langs/bash.mjs"),
  yaml: () => import("shiki/langs/yaml.mjs"),
  html: () => import("shiki/langs/html.mjs"),
  css: () => import("shiki/langs/css.mjs"),
  sql: () => import("shiki/langs/sql.mjs"),
  diff: () => import("shiki/langs/diff.mjs"),
  markdown: () => import("shiki/langs/markdown.mjs"),
  java: () => import("shiki/langs/java.mjs"),
  c: () => import("shiki/langs/c.mjs"),
  cpp: () => import("shiki/langs/cpp.mjs"),
  toml: () => import("shiki/langs/toml.mjs"),
};

const ALIASES: Record<string, string> = {
  ts: "typescript",
  js: "javascript",
  mjs: "javascript",
  cjs: "javascript",
  golang: "go",
  py: "python",
  rs: "rust",
  sh: "bash",
  shell: "bash",
  zsh: "bash",
  yml: "yaml",
  md: "markdown",
  "c++": "cpp",
  patch: "diff",
};

/** Canonical grammar name for a fence language, or null when unsupported. */
export function resolveLang(lang: string): string | null {
  const key = lang.trim().toLowerCase();
  const name = ALIASES[key] ?? key;
  return Object.hasOwn(GRAMMARS, name) ? name : null;
}

let core: Promise<HighlighterCore> | undefined;
const loadedLangs = new Map<string, Promise<void>>();
const cache = new Map<string, string | null>();
const CACHE_LIMIT = 200;

function getCore(): Promise<HighlighterCore> {
  core ??= (async () => {
    const [{ createHighlighterCore }, { createJavaScriptRegexEngine }, light, dark] = await Promise.all([
      import("shiki/core"),
      import("shiki/engine/javascript"),
      import("shiki/themes/github-light.mjs"),
      import("shiki/themes/github-dark.mjs"),
    ]);
    return createHighlighterCore({ themes: [light.default, dark.default], langs: [], engine: createJavaScriptRegexEngine() });
  })();
  core.catch(() => (core = undefined));
  return core;
}

async function ensureLang(hl: HighlighterCore, name: string): Promise<void> {
  let p = loadedLangs.get(name);
  if (!p) {
    p = GRAMMARS[name]!().then((m) => hl.loadLanguage(m.default as never));
    loadedLangs.set(name, p);
    p.catch(() => loadedLangs.delete(name));
  }
  return p;
}

/**
 * Highlighted HTML (Shiki's own escaped output, dual-theme CSS variables) for `code`,
 * or null when the language is unsupported or highlighting fails.
 */
export async function highlight(code: string, lang: string): Promise<string | null> {
  const name = resolveLang(lang);
  if (!name) return null;
  const key = `${name}\u0000${code}`;
  if (cache.has(key)) return cache.get(key) ?? null;
  try {
    const hl = await getCore();
    await ensureLang(hl, name);
    const html = hl.codeToHtml(code, { lang: name, themes: { light: "github-light", dark: "github-dark" }, defaultColor: false });
    if (cache.size >= CACHE_LIMIT) cache.delete(cache.keys().next().value as string);
    cache.set(key, html);
    return html;
  } catch {
    return null;
  }
}
